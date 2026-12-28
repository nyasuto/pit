package objects

import (
	"slices"

	"github.com/nyasuto/pit/pkg/hash"
)

// WalkHistory は、start とその祖先を1回ずつ visit に渡す。
// 並びは git log と同じで、見つかっている中から committer の日時が新しい順になる。
// visit が false を返すと、そこで終わる。
func (s *Store) WalkHistory(start hash.SHA1, visit func(hash.SHA1, *Commit) (more bool, err error)) error {
	type item struct {
		hash   hash.SHA1
		commit *Commit
	}
	var queue []item // 新しい順
	seen := map[hash.SHA1]bool{}
	push := func(h hash.SHA1) error {
		if seen[h] {
			return nil
		}
		seen[h] = true
		commit, err := s.ReadCommit(h)
		if err != nil {
			return err
		}
		// 同じ日時なら、先に見つかったものを先にする
		i := slices.IndexFunc(queue, func(other item) bool {
			return other.commit.Committer.When.Before(commit.Committer.When)
		})
		if i < 0 {
			i = len(queue)
		}
		queue = slices.Insert(queue, i, item{h, commit})
		return nil
	}

	if err := push(start); err != nil {
		return err
	}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		// 親が壊れていても子までは渡せるように、親を読む前に渡す
		more, err := visit(current.hash, current.commit)
		if err != nil || !more {
			return err
		}
		for _, parent := range current.commit.Parents {
			if err := push(parent); err != nil {
				return err
			}
		}
	}
	return nil
}
