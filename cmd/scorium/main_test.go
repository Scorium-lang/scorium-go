package main

import "testing"

func TestUTF16Position(t *testing.T) {
	got := utf16Position("name = \"😀\" ?\n", len("name = \"😀\" "))
	if got.Line != 0 || got.Character != 12 {
		t.Fatalf("position = %#v", got)
	}
}

func TestInvalidOptionIsUsageError(t *testing.T) {
	if got := run([]string{"check", "config.scor", "--wat"}); got != 2 {
		t.Fatalf("exit = %d, want 2", got)
	}
}
