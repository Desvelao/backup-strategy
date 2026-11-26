package diff

import (
	"strings"
	"testing"
)

func TestEqual(t *testing.T) {
	d, err := Unified("a", "b", "x\ny\n", "x\ny\n", 3)
	if err != nil || d != "" {
		t.Fatalf("d=%q err=%v", d, err)
	}
}

func TestChange(t *testing.T) {
	d, _ := Unified("old", "new", "a\nb\nc\n", "a\nB\nc\n", 3)
	want := "--- old\n+++ new\n@@ -1,3 +1,3 @@\n a\n-b\n+B\n c\n"
	if d != want {
		t.Fatalf("got:\n%s\nwant:\n%s", d, want)
	}
}

func TestAddAndRemove(t *testing.T) {
	d, _ := Unified("o", "n", "a\n", "a\nb\n", 3)
	if !strings.Contains(d, "@@ -1 +1,2 @@") || !strings.Contains(d, "+b\n") {
		t.Fatalf("add:\n%s", d)
	}
	d, _ = Unified("o", "n", "a\nb\n", "a\n", 3)
	if !strings.Contains(d, "-b\n") {
		t.Fatalf("remove:\n%s", d)
	}
}

func TestEmptyToContentAndBack(t *testing.T) {
	d, _ := Unified("o", "n", "", "a\nb\n", 3)
	if !strings.Contains(d, "@@ -0,0 +1,2 @@") {
		t.Fatalf("got:\n%s", d)
	}
	d, _ = Unified("o", "n", "a\nb\n", "", 3)
	if !strings.Contains(d, "@@ -1,2 +0,0 @@") {
		t.Fatalf("got:\n%s", d)
	}
}

func TestNoTrailingNewline(t *testing.T) {
	d, _ := Unified("o", "n", "a\nb", "a\nb\n", 3)
	if !strings.Contains(d, "\\ No newline at end of file") || !strings.Contains(d, "-b\n") || !strings.Contains(d, "+b\n") {
		t.Fatalf("got:\n%s", d)
	}
}

func TestSeparateHunks(t *testing.T) {
	var a, b []string
	for i := 0; i < 30; i++ {
		a = append(a, "line")
		b = append(b, "line")
	}
	a[2], b[2] = "X", "Y"
	a[25], b[25] = "P", "Q"
	d, _ := Unified("o", "n", strings.Join(a, "\n")+"\n", strings.Join(b, "\n")+"\n", 3)
	if strings.Count(d, "@@ -") != 2 {
		t.Fatalf("expected 2 hunks:\n%s", d)
	}
}

func TestMergedHunks(t *testing.T) {
	a := "1\n2\n3\n4\n5\n6\n7\n8\n"
	b := "1\nX\n3\n4\n5\nY\n7\n8\n"
	d, _ := Unified("o", "n", a, b, 3)
	if strings.Count(d, "@@ -") != 1 {
		t.Fatalf("expected 1 hunk:\n%s", d)
	}
}

func TestTooLarge(t *testing.T) {
	big := strings.Repeat("x\n", MaxLines+1)
	if _, err := Unified("o", "n", big, big+"y\n", 3); err != ErrTooLarge {
		t.Fatalf("err=%v", err)
	}
}
