package app

import (
	"fmt"
	"testing"
)

func TestFillDoesNotExpandValues(t *testing.T) {
	if got := Fill("{{a}} {{ b }}", map[string]string{"a": "{{b}}", "b": "x"}); got != "{{b}} x" {
		t.Error(got)
	}
	if got := fmt.Sprint(Variables("{{b}} {{a}}", "{{b}}")); got != "[b a]" {
		t.Error(got)
	}
}

func TestCheck(t *testing.T) {
	for _, x := range []struct {
		k, out, want string
		ok           bool
	}{{"contains", "Hello Rana", "rana", true}, {"not_contains", "a", "b", true}, {"equals", " a ", "a", true}, {"equals", "A", "a", false}, {"matches", "id 42", `\d+`, true}, {"valid_json", `{"a":1}`, "", true}, {"valid_json", "no", "", false}, {"max_length", "éé", "2", true}, {"max_length", "abc", "2", false}, {"other", "", "", false}} {
		if ok, _ := Check(x.k, x.out, x.want); ok != x.ok {
			t.Errorf("%+v", x)
		}
	}
}

func TestDiff(t *testing.T) {
	if got := fmt.Sprint(Diff("a\nb\nc", "a\nx\nc")); got != "[{same a} {del b} {add x} {same c}]" {
		t.Error(got)
	}
}
