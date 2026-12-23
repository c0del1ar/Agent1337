// Command gooslint enforces the repository's Go filename constraint policy.
// Run from the repository root: go run ./cmd/gooslint .
package main

import (
	"fmt"
	"os"

	"agent1337/internal/gooslint"
)

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	findings, err := gooslint.Lint(root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gooslint: %v\n", err)
		os.Exit(2)
	}
	for _, f := range findings {
		fmt.Fprintln(os.Stderr, f.String())
	}
	if len(findings) > 0 {
		os.Exit(1)
	}
}
