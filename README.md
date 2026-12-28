# 🕳️ Pit

**A tiny, educational Git implementation in Go**

Pitは、Gitの内部構造を学ぶために作る、小さくて可愛いGit実装です。

## 📝 プロジェクトの目的

- Gitの内部メカニズムを深く理解する
- Go言語でシンプルかつ読みやすい実装を作る
- 教育目的で、誰でも理解できるコードを書く
- 小さく始めて、徐々に機能を追加していく

## 🎯 コンセプト

```
"Small, Fast, and Educational"
```

本家Gitの複雑さを排除し、コア機能に集中

## 🏗️ アーキテクチャ

```
pit/
├── cmd/
│   ├── pit/
│   │   └── main.go          # CLIエントリーポイント
│   └── *.go                 # 各コマンド
├── internal/
│   ├── repo/                # .pit を探し、保存先をまとめて渡す
│   │   ├── repo.go          # .pit を探して開く
│   │   ├── init.go          # .pit を作る
│   │   └── owner.go         # 他人の .pit を使わない
│   ├── objects/             # Git Objects (Blob, Tree, Commit)
│   │   ├── blob.go
│   │   ├── tree.go
│   │   ├── commit.go
│   │   ├── tag.go           # 注釈付きタグ（読み取りだけ）
│   │   ├── history.go       # 祖先を新しい順にたどる
│   │   └── store.go         # .pit/objects の読み書き
│   ├── worktree/            # 作業ツリーのファイルをオブジェクトにする
│   │   └── worktree.go
│   ├── refs/                # References (branches, tags)
│   │   └── refs.go
│   ├── fsck/                # 保管内容の検査
│   │   └── fsck.go
│   ├── atomicfile/          # 途中で落ちても壊れない書き込み
│   │   └── atomicfile.go
│   └── index/               # Staging area（予定）
│       └── index.go
└── pkg/
    └── hash/                # SHA-1 hashing
        └── sha1.go
```

## 🚀 開発ロードマップ

### Phase 1: Core Objects（基本実装）✨
**目標**: Gitの3つの基本オブジェクトを実装

- [x] プロジェクト初期設定
- [x] Blob Object（ファイル内容の保存）
- [x] Tree Object（ディレクトリ構造）
- [x] Commit Object（コミット情報）
- [x] SHA-1ハッシュ計算
- [x] zlib圧縮・展開

**コマンド**:
```bash
pit hash-object <file>      # ファイルのハッシュを計算
pit hash-object -w <file>   # ファイルをBlob Objectとして保存
pit cat-file <hash>         # オブジェクトの内容を表示
```

### Phase 2: Basic Commands（基本コマンド）🛠️
**目標**: 最小限のGit操作を可能に

- [x] `pit init` - リポジトリ初期化
- [x] `pit write-tree` - リポジトリ全体をTree Objectとして保存
- [x] `pit commit-tree` / `pit update-ref` / `pit rev-parse` - 手動でのコミットと参照の操作
- [x] `pit log` - コミット履歴表示
- [x] `pit fsck` - 保管内容の検査
- [ ] `pit add` - ステージングエリアに追加
- [ ] `pit commit` - コミット作成
- [ ] `pit status` - 現在の状態表示

**この時点で**: 基本的なバージョン管理が可能に！

### Phase 3: Branches（ブランチ機能）🌿
**目標**: ブランチの作成と切り替え

- [ ] `pit branch` - ブランチ一覧・作成
- [ ] `pit checkout` - ブランチ切り替え
- [x] refs/heads/ の読み書き（`internal/refs`）
- [x] HEAD が指すブランチの読み取りと更新（`internal/refs`）
- [ ] HEAD を別のブランチに切り替える処理

### Phase 4: Diff & Merge（差分とマージ）🔀
**目標**: 変更の可視化と統合

- [ ] `pit diff` - 差分表示（簡易版）
- [ ] `pit merge` - Fast-forwardマージのみ
- [ ] 3-way mergeの基礎実装（チャレンジ）

### Phase 5: Remote（リモート機能）🌍
**目標**: 他のPitリポジトリとの同期

- [ ] `pit clone` - ローカルクローン
- [ ] `pit push` - ローカルプッシュ
- [ ] `pit pull` - ローカルプル
- [ ] Packfile形式の実装（Optional）

### Phase 6: Performance（最適化）⚡
**目標**: 実用的な速度を実現

- [ ] オブジェクトキャッシュ
- [ ] インデックスの最適化
- [ ] 並行処理の導入
- [ ] ベンチマークテスト

## 🎓 学習ポイント

各フェーズで学べること：

1. **ファイルシステムとデータ構造**
   - Content-Addressable Storage
   - Merkle Tree構造

2. **圧縮アルゴリズム**
   - zlib圧縮の仕組み
   - データの効率的な保存

3. **ハッシュ関数**
   - SHA-1の役割
   - 整合性の保証

4. **グラフ理論**
   - DAG（有向非巡回グラフ）
   - コミットグラフの走査

## 🚦 Getting Started

```bash
# リポジトリのクローン
git clone https://github.com/nyasuto/pit.git

# ビルド
cd pit
go build -o pit cmd/pit/main.go

# このターミナルで pit と打てるようにする
export PATH="$PWD:$PATH"

# 最初のコマンドを試す
pit init my-repo
cd my-repo
echo "Hello, Pit!" > hello.txt
pit cat-file -p $(pit hash-object -w hello.txt)
```

### 履歴を作る

`pit add` と `pit commit` はまだないので、リポジトリ全体を手動でコミットします。

```bash
# 最初のコミットには親がない
C=$(pit commit-tree $(pit write-tree) -m "最初のコミット")
pit update-ref refs/heads/main $C

# 2つ目からは -p で親を指定する
C=$(pit commit-tree $(pit write-tree) -p main -m "2つ目のコミット")
pit update-ref refs/heads/main $C

pit log                      # 履歴を表示
pit log -n 20 --format='%H%x09%aI%x09%s'   # プログラム向け: ハッシュ、日時、題名をタブ区切りで
pit rev-parse main           # 参照や短縮ハッシュを完全なハッシュにする（なければ0以外で終了）
pit fsck                     # 壊れた内容や切れたつながりを "ハッシュ<TAB>理由" で表示（あれば0以外で終了）
```

git と同じく、サブディレクトリからも使えます。`.pit` は親ディレクトリへさかのぼって探し、
`write-tree` はどこで実行してもリポジトリ全体を対象にします。リポジトリの外ではエラーになります。

ほかの利用者が持つリポジトリは、git と同じく使わずにエラーにします。信用できる場所なら、
環境変数 `PIT_SAFE_DIRECTORY` にリポジトリの最上位の絶対パス（全部なら `*`）を入れてください。

コミットやオブジェクトは、どのコマンドでも、完全なハッシュ、短縮ハッシュ、`HEAD`、ブランチ名のどれでも指定できます。
ただし、注釈付きタグはまだたどらないので、使えるのは `rev-parse` と `cat-file` だけです。
packfile もまだ読めません。`fsck` は packfile の外だけを調べて、0以外で終了します。
`commit-tree` の `-p` を複数付けるとマージコミットになり、`log` は両方の親をたどります。

`log --format` には、`medium`（既定）、`oneline`、または git と同じ項目を並べた行を指定できます。
使えるのは、`%H`（ハッシュ）、`%h`（短縮ハッシュ）、`%an`（作成者の名前）、`%ae`（メール）、`%aI`（日時）、
`%s`（題名）、`%n`（改行）、`%x09`（16進数で書いた1バイト。この例はタブ）、`%%` です。
題名にはタブが入ることもあるので、プログラムで読むなら最後に置いてください。
`encoding` の指定があるコミットも、UTF-8 には変換せずにそのまま表示します。

`-m` を複数付けると、空行で区切った段落になります（1つ目が題名、2つ目からが本文）。

作成者は `--author-name` と `--author-email`、または環境変数 `PIT_AUTHOR_NAME` と
`PIT_AUTHOR_EMAIL` で指定します。省くとログイン名とホスト名を使います。

## 🧪 テスト

```bash
# すべてのテスト
go test ./...

# 本家gitとの照合と、保存中の強制終了のテストだけ
make git-test
```

## 📊 進捗状況

| Phase | 状態 | 進捗 |
|-------|------|------|
| Phase 1: Core Objects | ✅ 完了 | 100% |
| Phase 2: Basic Commands | 🚧 進行中 | 70% |
| Phase 3: Branches | ⏳ 待機中 | 0% |
| Phase 4: Diff & Merge | ⏳ 待機中 | 0% |
| Phase 5: Remote | ⏳ 待機中 | 0% |
| Phase 6: Performance | ⏳ 待機中 | 0% |

## 🤝 コントリビューション

個人学習プロジェクトですが、以下は大歓迎です：

- バグ報告
- コードレビュー
- アイデアの提案
- ドキュメントの改善

## 📚 参考資料

- [Pro Git - Git Internals](https://git-scm.com/book/en/v2/Git-Internals-Plumbing-and-Porcelain)
- [Write yourself a Git!](https://wyag.thb.lt/)
- [Building Git](https://shop.jcoglan.com/building-git/)

## 🏷️ バージョニング

- v0.1.0 - Phase 1 完了（Core Objects）
- v0.2.0 - Phase 2 完了（Basic Commands）
- v0.3.0 - Phase 3 完了（Branches）
- v1.0.0 - Phase 4 完了（基本機能完成）

## 📄 ライセンス

MIT License - 学習目的で自由に使用・改変してください

## 🕳️ なぜ「Pit」？

Git（ギット）の内部を掘り下げる「穴（Pit）」のように、深く学ぶプロジェクト：
- **深い**: Gitの内部構造を深く理解
- **掘る**: 表面的でなく、本質を掘り下げる
- **学ぶ**: 知識の穴を埋める教育ツール
