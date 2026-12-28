package objects

import (
	"bytes"
	"fmt"

	"github.com/nyasuto/pit/pkg/hash"
)

type ObjectType string

const (
	ObjectTypeBlob   ObjectType = "blob"
	ObjectTypeTree   ObjectType = "tree"
	ObjectTypeCommit ObjectType = "commit"
	ObjectTypeTag    ObjectType = "tag" // 注釈付きタグ（作るコマンドはまだない）
)

// known は、git にある4つの種類のどれかなら true を返す。
func (t ObjectType) known() bool {
	switch t {
	case ObjectTypeBlob, ObjectTypeTree, ObjectTypeCommit, ObjectTypeTag:
		return true
	default:
		return false
	}
}

type ObjectMode uint32

const (
	// Git標準ファイルモード
	ModeFile       ObjectMode = 0100644 // 通常ファイル
	ModeExecutable ObjectMode = 0100755 // 実行可能ファイル
	ModeSymlink    ObjectMode = 0120000 // シンボリックリンク
	ModeDir        ObjectMode = 0040000 // ディレクトリ
	ModeSubmodule  ObjectMode = 0160000 // サブモジュール
)

// Canonical は、古い git などが作った 0100664 のようなモードを、git と同じ規則で
// 上の5つのどれかに直す。書き戻すときは、ハッシュが変わらないように元のモードを使うこと。
func (m ObjectMode) Canonical() ObjectMode {
	switch m & 0170000 { // ファイルの種類を表す部分
	case ModeFile & 0170000:
		if m&0100 != 0 {
			return ModeExecutable
		}
		return ModeFile
	case ModeSymlink:
		return ModeSymlink
	case ModeDir:
		return ModeDir
	default:
		return ModeSubmodule
	}
}

// ObjectType は、このモードの項目が指すオブジェクトの種類を返す。
func (m ObjectMode) ObjectType() ObjectType {
	switch m.Canonical() {
	case ModeDir:
		return ObjectTypeTree
	case ModeSubmodule:
		return ObjectTypeCommit
	default:
		return ObjectTypeBlob
	}
}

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
		fmt.Fprintf(&buf, "%06o %s %s\t%s\n", entry.Mode.Canonical(), entry.Mode.ObjectType(), entry.Hash, quotePath(entry.Name))
	}
	return buf.Bytes(), nil
}
