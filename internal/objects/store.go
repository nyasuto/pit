package objects

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/nyasuto/pit/internal/atomicfile"
	"github.com/nyasuto/pit/pkg/hash"
)

// Store は、1つのリポジトリのオブジェクト置き場（.pit/objects）を読み書きする。
type Store struct {
	dir string
}

// NewStore は dir をオブジェクト置き場として使う Store を返す。
func NewStore(dir string) *Store {
	return &Store{dir: dir}
}

// path は h のオブジェクトを置くパスを返す。
func (s *Store) path(h hash.SHA1) string {
	name := h.String()
	return filepath.Join(s.dir, name[:2], name[2:])
}

// ReadUnverified は、内容が h と合うかを確かめずに h のオブジェクトを読む。
// git の cat-file と同じく、壊れた内容も調べられるようにするためのもの。
// 内容を信用して使うところでは ReadVerified を使う。
func (s *Store) ReadUnverified(h hash.SHA1) (object, error) {
	obj, err := readFile(s.path(h))
	if errors.Is(err, fs.ErrNotExist) {
		if err := s.checkPacks(); err != nil {
			return object{}, fmt.Errorf("object %s is not found: %w", h, err)
		}
		return object{}, fmt.Errorf("object %s does not exist", h)
	}
	if err != nil {
		return object{}, fmt.Errorf("object %s cannot be read: %w", h, err)
	}
	return obj, nil
}

// ReadVerified は h のオブジェクトを読み、内容のハッシュが h と合うことも確かめる。
func (s *Store) ReadVerified(h hash.SHA1) (object, error) {
	obj, err := s.ReadUnverified(h)
	if err != nil {
		return object{}, err
	}
	if obj.Hash != h {
		return object{}, fmt.Errorf("object %s is broken: content hashes to %s", h, obj.Hash)
	}
	return obj, nil
}

// ReadCommit は h のcommitを読み取る。内容がハッシュと合わなければエラーにする。
func (s *Store) ReadCommit(h hash.SHA1) (*Commit, error) {
	obj, err := s.ReadVerified(h)
	if err != nil {
		return nil, err
	}
	if obj.Type != ObjectTypeCommit {
		return nil, fmt.Errorf("object %s is a %s, not a commit", h, obj.Type)
	}
	commit, err := ParseCommit(obj.Content())
	if err != nil {
		return nil, fmt.Errorf("object %s: %w", h, err)
	}
	return commit, nil
}

// FindByPrefix は、ハッシュが prefix（小文字の16進数で2文字以上）で始まるオブジェクトを探す。
func (s *Store) FindByPrefix(prefix string) ([]hash.SHA1, error) {
	if len(prefix) < 2 {
		return nil, fmt.Errorf("hash prefix %q is too short", prefix)
	}
	entries, err := os.ReadDir(filepath.Join(s.dir, prefix[:2]))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var found []hash.SHA1
	for _, entry := range entries {
		name := prefix[:2] + entry.Name()
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		// 書き込み途中の一時ファイルなど、ハッシュでない名前は無視する
		if h, err := hash.Parse(name); err == nil {
			found = append(found, h)
		}
	}
	return found, nil
}

// Write は o を保存する。エラーなく返れば、o は読み出せる状態でディスクにある。
func (s *Store) Write(o object) error {
	if !o.Type.known() {
		return fmt.Errorf("unsupported object type: %s", o.Type)
	}
	// 名前が内容のハッシュなので、正しく読めるものがあれば書く必要がない。
	// 壊れて読めないものが残っていたら、下で正しい内容に置き換える。
	intact, err := s.intact(o.Hash)
	if intact || err != nil {
		return err
	}

	// zlib で圧縮
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	if _, err := zw.Write(o.Data); err != nil {
		_ = zw.Close()
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}

	// Git は0444で置くことが多い（読み取り専用）
	return atomicfile.Write(s.path(o.Hash), buf.Bytes(), 0o444)
}

// intact は、h のオブジェクトがあって、壊れずに読めるかを返す。
// 大きなファイルでもメモリを使わないように、中身をためずにハッシュだけを計算する。
// 権限がなくて確かめられないときはエラーにする。ほかの人のものを置き換えないため。
func (s *Store) intact(h hash.SHA1) (bool, error) {
	f, err := os.Open(s.path(h))
	if errors.Is(err, fs.ErrPermission) {
		return false, err
	}
	if err != nil {
		return false, nil
	}
	defer func() { _ = f.Close() }()

	_, got, err := inflate(f, io.Discard)
	return err == nil && got == h, nil
}

// ErrPackUnsupported は、読めない形式（packfile）で保存されたオブジェクトがあることを表す。
var ErrPackUnsupported = errors.New("packfiles are not supported")

// checkPacks は、packfile があれば ErrPackUnsupported を返す。
func (s *Store) checkPacks() error {
	dir := filepath.Join(s.dir, "pack")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		// ほかに、索引（.idx など）や、git が中断したときの一時ファイルが置かれる
		if filepath.Ext(entry.Name()) == ".pack" {
			return fmt.Errorf("%w: %s", ErrPackUnsupported, filepath.Join(dir, entry.Name()))
		}
	}
	return nil
}

// Has は、h のオブジェクトが1つのファイルとしてあるかを返す。中身は確かめない。
// packfile の中は見ない。権限などで確かめられないときも false になる。
func (s *Store) Has(h hash.SHA1) bool {
	_, err := os.Stat(s.path(h))
	return err == nil
}

// List は、1つずつのファイルで保存されている全オブジェクトのハッシュを、小さい順に返す。
// packfile があるときは、結果と一緒に ErrPackUnsupported も返す。
// unknown には、オブジェクトの名前になっていないファイルのパスが入る。
func (s *Store) List() (hashes []hash.SHA1, unknown []string, err error) {
	dirs, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, nil, err
	}
	for _, dir := range dirs {
		dirPath := filepath.Join(s.dir, dir.Name())
		// git が .pit を操作すると、info と pack を作ることがある
		if dir.Name() == "info" || dir.Name() == "pack" {
			continue
		}
		if !dir.IsDir() || len(dir.Name()) != 2 {
			unknown = append(unknown, dirPath)
			continue
		}
		files, err := os.ReadDir(dirPath)
		if err != nil {
			return nil, nil, err
		}
		for _, file := range files {
			if strings.HasPrefix(file.Name(), atomicfile.TempPrefix) {
				continue // 書き込み中に落ちた残り
			}
			name := dir.Name() + file.Name()
			h, err := hash.Parse(name)
			// 大文字の名前は、読み取るときのパスと合わないので使えない
			if err != nil || h.String() != name {
				unknown = append(unknown, filepath.Join(dirPath, file.Name()))
				continue
			}
			hashes = append(hashes, h)
		}
	}
	return hashes, unknown, s.checkPacks()
}

func readFile(path string) (object, error) {
	f, err := os.Open(path)
	if err != nil {
		return object{}, err
	}
	defer func() { _ = f.Close() }()

	var data bytes.Buffer
	t, h, err := inflate(f, &data)
	if err != nil {
		return object{}, err
	}
	return object{Type: t, Hash: h, Data: data.Bytes()}, nil
}

// maxHeader はヘッダー（"種類 長さ"）の長さの上限。git が使う種類と長さなら、これに収まる。
const maxHeader = 64

// inflate は、保存された形の r を展開して w に書き、種類と内容のハッシュを返す。
// git が壊れていると見なすものは、読むときも保存するときも同じ判断になるように、ここで断る。
func inflate(r io.Reader, w io.Writer) (ObjectType, hash.SHA1, error) {
	src := bufio.NewReader(r)
	zr, err := zlib.NewReader(src)
	if err != nil {
		return "", hash.SHA1{}, err
	}
	hasher := hash.New()
	w = io.MultiWriter(hasher, w)

	content := bufio.NewReaderSize(zr, maxHeader)
	header, err := content.ReadSlice(0)
	if errors.Is(err, io.EOF) || errors.Is(err, bufio.ErrBufferFull) {
		return "", hash.SHA1{}, errors.New("invalid object: no header")
	}
	if err != nil {
		return "", hash.SHA1{}, err
	}
	typeName, sizeText, _ := strings.Cut(string(header[:len(header)-1]), " ")
	size, err := strconv.ParseInt(sizeText, 10, 62) // 下で1を足すので、int64 より1ビット小さくする
	if err != nil || size < 0 || strconv.FormatInt(size, 10) != sizeText {
		return "", hash.SHA1{}, fmt.Errorf("invalid object: header %q", header)
	}
	objType := ObjectType(typeName)
	if !objType.known() {
		return "", hash.SHA1{}, fmt.Errorf("unknown object type %q", typeName)
	}
	if _, err := w.Write(header); err != nil {
		return "", hash.SHA1{}, err
	}

	// 書かれた長さより1バイトだけ多く読もうとして、ちょうどで終わることを確かめる。
	// 全部は展開しない。小さなファイルが、展開すると巨大になることがあるため。
	n, err := io.CopyN(w, content, size+1)
	if err == nil {
		return "", hash.SHA1{}, fmt.Errorf("invalid object: longer than %d bytes", size)
	}
	if !errors.Is(err, io.EOF) {
		return "", hash.SHA1{}, err
	}
	if n != size {
		return "", hash.SHA1{}, fmt.Errorf("invalid object: %d bytes, not %d", n, size)
	}
	if _, err := src.ReadByte(); !errors.Is(err, io.EOF) {
		return "", hash.SHA1{}, errors.New("invalid object: garbage at the end")
	}
	return objType, hasher.Sum(), nil
}
