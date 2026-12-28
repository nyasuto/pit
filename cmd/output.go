package cmd

import "fmt"

// printLine は結果を標準出力に1行で出す。
// 書けなかったことを呼び出し側が知れるように、fmt.Println と違ってエラーを必ず返させる。
func printLine(v any) error {
	if _, err := fmt.Println(v); err != nil {
		return fmt.Errorf("failed to write output: %w", err)
	}
	return nil
}
