package platform

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
	"time"
)

func TestPassword(t *testing.T) {
	h := HashPassword("correct horse")
	if !CheckPassword(h, "correct horse") || CheckPassword(h, "wrong") || CheckPassword("", "") {
		t.Fatal("password check is wrong")
	}
}

func TestSeal(t *testing.T) {
	a := &App{Cfg: Config{Secret: "one"}}
	s := a.Seal("token")
	if s == "token" || a.Open(s) != "token" {
		t.Fatal("round trip failed")
	}
	if (&App{Cfg: Config{Secret: "two"}}).Open(s) != "" {
		t.Fatal("opened with another key")
	}
}

func TestStripeSignature(t *testing.T) {
	now, body := time.Now(), []byte(`{"a":1}`)
	sign := func(at time.Time) string {
		m := hmac.New(sha256.New, []byte("s"))
		fmt.Fprintf(m, "%d.%s", at.Unix(), body)
		return fmt.Sprintf("t=%d,v1=%s", at.Unix(), hex.EncodeToString(m.Sum(nil)))
	}
	if !validStripeSignature("s", sign(now), body, now) {
		t.Error("valid signature refused")
	}
	if validStripeSignature("s", sign(now.Add(-time.Hour)), body, now) || validStripeSignature("x", sign(now), body, now) || validStripeSignature("", sign(now), body, now) {
		t.Error("invalid signature accepted")
	}
}

func TestCSVSafe(t *testing.T) {
	if csvSafe("=1+1") != "'=1+1" || csvSafe("-5") != "-5" || csvSafe(" =1+1") != "' =1+1" || csvSafe("＝1+1") != "'＝1+1" || csvSafe("text") != "text" {
		t.Error("formula escaping is wrong")
	}
}

func TestMarkdown(t *testing.T) {
	for in, want := range map[string]string{
		"## Hi\n- **a**":               "<h4>Hi</h4><ul><li><b>a</b></li></ul>",
		"<script>x</script>":           "<p>&lt;script&gt;x&lt;/script&gt;</p>",
		"[a](javascript:x)":            "<p>[a](javascript:x)</p>",
		`[a](https://x.co/"onclick=1)`: `<p><a href="https://x.co/&#34;onclick=1" rel="noopener nofollow">a</a></p>`,
		"Source: https://x.co/a.":      `<p>Source: <a href="https://x.co/a" rel="noopener nofollow">https://x.co/a</a>.</p>`,
	} {
		if got := string(Markdown(in)); got != want {
			t.Errorf("%q\n got %s\nwant %s", in, got, want)
		}
	}
}
