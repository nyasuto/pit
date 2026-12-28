// Package refs は、ブランチなどの参照（.pit/HEAD と .pit/refs/）を扱う。
package refs

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/nyasuto/pit/internal/atomicfile"
	"github.com/nyasuto/pit/internal/objects"
	"github.com/nyasuto/pit/pkg/hash"
)

const (
	head           = "HEAD"
	symbolicPrefix = "ref:"
)

// ErrNotFound は、参照がまだないことを表す。
var ErrNotFound = errors.New("ref not found")

var (
	fullHash  = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)
	shortHash = regexp.MustCompile(`^[0-9a-fA-F]{4,39}$`)
)

// Store は、1つのリポジトリの参照を読み書きする。
type Store struct {
	dir     string // .pit のパス
	objects *objects.Store
}

// NewStore は .pit のパス dir にある参照を扱う Store を返す。
// objects は、短縮ハッシュを完全なハッシュにするときに使う。
func NewStore(dir string, objects *objects.Store) *Store {
	return &Store{dir: dir, objects: objects}
}

// validate は、refs/ の外を指す名前と、Gitが参照に使えない名前を断る。
func validate(name string) error {
	invalid := fmt.Errorf("invalid ref name %q", name)
	parts := strings.Split(name, "/")
	if len(parts) < 2 || parts[0] != "refs" {
		return invalid
	}
	for _, part := range parts {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return invalid
		}
	}
	if strings.Contains(name, "..") || strings.Contains(name, "@{") ||
		strings.HasSuffix(name, ".") || strings.ContainsAny(name, " ~^:?*[\\") {
		return invalid
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return invalid
		}
	}
	return nil
}

func (s *Store) path(name string) string {
	return filepath.Join(s.dir, filepath.FromSlash(name))
}

// Head は HEAD が指すブランチの名前を返す。
// HEAD がコミットを直接指しているときは "HEAD" を返す。
func (s *Store) Head() (string, error) {
	data, err := os.ReadFile(s.path(head))
	if err != nil {
		return "", err
	}
	content := strings.TrimSpace(string(data))
	name, symbolic := strings.CutPrefix(content, symbolicPrefix)
	if !symbolic {
		// 壊れた HEAD をコミットの直接指定と取り違えると、更新のときに上書きしてしまう
		if _, err := hash.Parse(content); err != nil {
			return "", fmt.Errorf("HEAD is broken: %w", err)
		}
		return head, nil
	}
	name = strings.TrimSpace(name)
	if err := validate(name); err != nil {
		return "", fmt.Errorf("HEAD: %w", err)
	}
	return name, nil
}

// Read は参照が指すハッシュを返す。参照がなければ ErrNotFound を返す。
func (s *Store) Read(name string) (hash.SHA1, error) {
	if name == head {
		var err error
		if name, err = s.Head(); err != nil {
			return hash.SHA1{}, err
		}
	} else if err := validate(name); err != nil {
		return hash.SHA1{}, err
	}

	// refs/heads のようなディレクトリや、refs/heads/main/x も「ない」と扱う
	info, err := os.Stat(s.path(name))
	if isNotFound(err) || (err == nil && info.IsDir()) {
		return hash.SHA1{}, fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	if err != nil {
		return hash.SHA1{}, err
	}
	data, err := os.ReadFile(s.path(name))
	if err != nil {
		return hash.SHA1{}, err
	}
	h, err := hash.Parse(strings.TrimSpace(string(data)))
	if err != nil {
		return hash.SHA1{}, fmt.Errorf("ref %s is broken: %w", name, err)
	}
	return h, nil
}

// List は .pit/refs にある全参照の名前を返す。
func (s *Store) List() ([]string, error) {
	var names []string
	root := s.path("refs")
	err := filepath.WalkDir(root, func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// 書き込み中に落ちた残りは、参照として数えない
		if entry.IsDir() || strings.HasPrefix(entry.Name(), atomicfile.TempPrefix) {
			return nil
		}
		name, err := filepath.Rel(s.dir, p)
		if err != nil {
			return err
		}
		names = append(names, filepath.ToSlash(name))
		return nil
	})
	return names, err
}

// Update は参照を h に向ける。HEAD を渡すと、HEAD が指すブランチを更新する。
func (s *Store) Update(name string, h hash.SHA1) error {
	if name == head {
		var err error
		if name, err = s.Head(); err != nil {
			return err
		}
	} else if err := validate(name); err != nil {
		return err
	}
	return atomicfile.Write(s.path(name), []byte(h.String()+"\n"), 0o666)
}

// Resolve は、完全なハッシュ、参照の名前、短縮ハッシュの順に試して、
// 完全なハッシュにする。完全なハッシュは、オブジェクトの有無を調べずに返す。
func (s *Store) Resolve(rev string) (hash.SHA1, error) {
	if fullHash.MatchString(rev) {
		return hash.Parse(rev)
	}

	// 名前を探す順は git と同じ
	names := []string{rev, "refs/" + rev, "refs/tags/" + rev, "refs/heads/" + rev}
	for _, name := range names {
		if name != head && validate(name) != nil {
			continue
		}
		h, err := s.Read(name)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		return h, err
	}

	if shortHash.MatchString(rev) {
		found, err := s.objects.FindByPrefix(strings.ToLower(rev))
		if err != nil {
			return hash.SHA1{}, err
		}
		switch len(found) {
		case 0:
		case 1:
			return found[0], nil
		default:
			return hash.SHA1{}, fmt.Errorf("short hash %q is ambiguous: %d objects match", rev, len(found))
		}
	}
	return hash.SHA1{}, fmt.Errorf("unknown revision %q", rev)
}

func isNotFound(err error) bool {
	// refs/heads/main がファイルのとき、refs/heads/main/x は ENOTDIR になる
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}
