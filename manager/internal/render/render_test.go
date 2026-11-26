package render

import "testing"

func TestResolve(t *testing.T) {
	got, err := Resolve(map[string]string{
		"a": "/x",
		"b": "<% .a %>/y",
		"c": "<% .b %>/z",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got["c"] != "/x/y/z" {
		t.Fatalf("c = %q", got["c"])
	}
}

func TestResolveCycle(t *testing.T) {
	if _, err := Resolve(map[string]string{"a": "<% .b %>", "b": "<% .a %>"}); err == nil {
		t.Fatal("expected error for cycle")
	}
}

func TestMissingKey(t *testing.T) {
	if _, err := Render("t", "<% .nope %>", map[string]string{}); err == nil {
		t.Fatal("expected error for unknown key")
	}
}

func TestOtherSyntaxUntouched(t *testing.T) {
	in := "${VAR:-1} {{ index .Config.Labels \"x\" }} [[ -n $a ]]"
	out, err := Render("t", in, map[string]string{})
	if err != nil || out != in {
		t.Fatalf("out=%q err=%v", out, err)
	}
}
