package objects

import (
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

type ObjectType string

const (
	ObjectTypeBlob   ObjectType = "blob"
	ObjectTypeTree   ObjectType = "tree"
	ObjectTypeCommit ObjectType = "commit"
)

type ObjectMode uint32

const (
	// Git標準ファイルモード
	ModeFile       ObjectMode = 0100644 // 通常ファイル
	ModeExecutable ObjectMode = 0100755 // 実行可能ファイル
	ModeSymlink    ObjectMode = 0120000 // シンボリックリンク
	ModeDir        ObjectMode = 0040000 // ディレクトリ
	ModeSubmodule  ObjectMode = 0160000 // サブモジュール
)

// ObjectType は、このモードの項目が指すオブジェクトの種類を返す。
func (m ObjectMode) ObjectType() ObjectType {
	switch m {
	case ModeDir:
		return ObjectTypeTree
	case ModeSubmodule:
		return ObjectTypeCommit
	default:
		return ObjectTypeBlob
	}
}

const gitObjectsDir = ".pit/objects"

type object struct {
	Type ObjectType // Type of the object (e.g., "blob", "tree", "commit")
	Hash hash.SHA1  // SHA1 hash of the object
	Data []byte     // ヘッダー（"種類 長さ\0"）を含む、保存する形そのままの内容
}

func New(t ObjectType, data []byte) object {

	size := len(data)
	header := []byte(fmt.Sprintf("%s %d\x00", t, size))

	content := append(header, data...)
	h := hash.Hash(content)

	return object{
		Type: t,
		Hash: h,
		Data: content,
	}
}

// Content はヘッダーを除いた中身を返す。
func (o *object) Content() []byte {
	return o.Data[bytes.IndexByte(o.Data, 0)+1:]
}

// Format は cat-file -p で表示する内容を返す。
func (o *object) Format() ([]byte, error) {
	if o.Type != ObjectTypeTree {
		// blobとcommitは保存した中身をそのまま返す
		return o.Content(), nil
	}
	// treeはハッシュがバイナリなので、人間が読める形式に変換
	tree, err := ParseTree(o.Content())
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	for _, entry := range tree.Entries {
		fmt.Fprintf(&buf, "%o %s %s\t%s\n", entry.Mode, entry.Mode.ObjectType(), entry.Hash, entry.Name)
	}
	return buf.Bytes(), nil
}

func ReadFromHash(hashString string) (obj object, err error) {
	h, err := hash.Parse(hashString)
	if err != nil {
		return object{}, fmt.Errorf("invalid hash: %s", hashString)
	}
	path := filepath.Join(gitObjectsDir, h.String()[:2], h.String()[2:])
	return Read(path)
}

// ReadVerified は h のオブジェクトを読み、内容のハッシュが h と合うことも確かめる。
func ReadVerified(h hash.SHA1) (object, error) {
	obj, err := ReadFromHash(h.String())
	if errors.Is(err, fs.ErrNotExist) {
		return object{}, fmt.Errorf("object %s does not exist", h)
	}
	if err != nil {
		return object{}, fmt.Errorf("object %s cannot be read: %w", h, err)
	}
	if obj.Hash != h {
		return object{}, fmt.Errorf("object %s is broken: content hashes to %s", h, obj.Hash)
	}
	return obj, nil
}

// FindByPrefix は、ハッシュが prefix（小文字の16進数で2文字以上）で始まるオブジェクトを探す。
func FindByPrefix(prefix string) ([]hash.SHA1, error) {
	if len(prefix) < 2 {
		return nil, fmt.Errorf("hash prefix %q is too short", prefix)
	}
	entries, err := os.ReadDir(filepath.Join(gitObjectsDir, prefix[:2]))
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

func Read(path string) (object, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return object{}, err
	}
	zr, err := zlib.NewReader(bytes.NewReader(raw))
	if err != nil {
		return object{}, err
	}
	defer zr.Close()

	inflated, err := io.ReadAll(zr)
	if err != nil {
		return object{}, err
	}
	// 先頭のヘッダーを解析
	headerEnd := bytes.IndexByte(inflated, 0)
	if headerEnd < 0 {
		return object{}, fmt.Errorf("invalid object data: no header found")
	}
	header := inflated[:headerEnd]
	data := inflated[headerEnd+1:]
	// ヘッダーからタイプとサイズを取得
	parts := bytes.SplitN(header, []byte(" "), 2)
	if len(parts) != 2 {
		return object{}, fmt.Errorf("invalid object header: %s", header)
	}
	t := ObjectType(parts[0])
	size := len(data)

	// サイズをヘッダーから取得
	sizeInHeader, err := strconv.Atoi(string(parts[1]))
	if err != nil {
		return object{}, fmt.Errorf("invalid object header: %s", header)
	}
	if size != sizeInHeader {
		return object{}, fmt.Errorf("object size mismatch: expected %d, got %d", sizeInHeader, size)
	}
	h := hash.Hash(inflated)
	return object{
		Type: t,
		Hash: h,
		Data: inflated,
	}, nil
}

func Write(o object) (name string, err error) {
	if o.Type != ObjectTypeBlob && o.Type != ObjectTypeTree && o.Type != ObjectTypeCommit {
		return "", fmt.Errorf("unsupported object type: %s", o.Type)
	}
	hex := o.Hash.String()
	if len(hex) < 3 {
		return "", fmt.Errorf("invalid hash: %q", hex)
	}
	dir := filepath.Join(gitObjectsDir, hex[:2])
	path := filepath.Join(dir, hex[2:])
	// 名前が内容のハッシュなので、すでにあれば書く必要がない
	if _, err := os.Stat(path); err == nil {
		return path, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	// zlib で圧縮
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	if _, err := zw.Write([]byte(o.Data)); err != nil {
		_ = zw.Close()
		return "", err
	}
	if err := zw.Close(); err != nil {
		return "", err
	}

	// Git は0444で置くことが多い（読み取り専用）
	if err := atomicfile.Write(path, buf.Bytes(), 0o444); err != nil {
		return "", err
	}

	return path, nil
}

// List は保存されている全オブジェクトのハッシュを、小さい順に返す。
// unknown には、オブジェクトの名前になっていないファイルのパスが入る。
func List() (hashes []hash.SHA1, unknown []string, err error) {
	dirs, err := os.ReadDir(gitObjectsDir)
	if err != nil {
		return nil, nil, err
	}
	for _, dir := range dirs {
		dirPath := filepath.Join(gitObjectsDir, dir.Name())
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
	return hashes, unknown, nil
}
