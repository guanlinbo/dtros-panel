package seal

import (
	"bytes"
	"crypto/rand"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
)

func keypair(t *testing.T) (string, string) {
	t.Helper()
	var buf bytes.Buffer
	pub, err := Keygen(&buf, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(pub, "age1pq1") || !strings.Contains(buf.String(), "# public key: "+pub) {
		t.Fatalf("unexpected key output")
	}
	return pub, buf.String()
}

func TestRoundTrip(t *testing.T) {
	pub1, id1 := keypair(t)
	pub2, id2 := keypair(t)
	_, other := keypair(t)
	rs, err := ParseRecipients(pub1 + ", " + pub2 + "\n")
	if err != nil || len(rs) != 2 {
		t.Fatal(rs, err)
	}
	plain := make([]byte, 3<<20+17) // 跨越多个 64 KiB 分块
	if _, err = rand.Read(plain); err != nil {
		t.Fatal(err)
	}
	var sealed bytes.Buffer
	if err = Encrypt(&sealed, bytes.NewReader(plain), rs); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed.Bytes(), plain[:64]) {
		t.Fatal("plaintext visible in ciphertext")
	}
	// 任一接收者都能解密。
	for _, id := range []string{id1, id2} {
		var out bytes.Buffer
		if err = Decrypt(&out, bytes.NewReader(sealed.Bytes()), strings.NewReader(id)); err != nil || !bytes.Equal(out.Bytes(), plain) {
			t.Fatal("round trip failed", err)
		}
	}
	// 非接收者不能解密。
	if err = Decrypt(&bytes.Buffer{}, bytes.NewReader(sealed.Bytes()), strings.NewReader(other)); err == nil {
		t.Fatal("foreign identity decrypted")
	}
	// 截断与篡改都失败。
	cut := sealed.Bytes()[:sealed.Len()-100]
	if err = Decrypt(&bytes.Buffer{}, bytes.NewReader(cut), strings.NewReader(id1)); err == nil {
		t.Fatal("truncated ciphertext accepted")
	}
	flipped := bytes.Clone(sealed.Bytes())
	flipped[len(flipped)/2] ^= 1
	if err = Decrypt(&bytes.Buffer{}, bytes.NewReader(flipped), strings.NewReader(id1)); err == nil {
		t.Fatal("tampered ciphertext accepted")
	}
	// 私钥可推导回公钥。
	got, err := Recipients(strings.NewReader(id1))
	if err != nil || len(got) != 1 || got[0] != pub1 {
		t.Fatal("recipient derivation", got, err)
	}
}

func TestRejects(t *testing.T) {
	classic, err := age.GenerateX25519Identity() //nolint:staticcheck // 生成传统密钥正是为了验证其被拒绝
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", " , ", classic.Recipient().String(), "ssh-ed25519 AAAA", "AGE-SECRET-KEY-1XYZ"} {
		if _, err := ParseRecipients(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if _, err := Recipients(strings.NewReader(classic.String())); err == nil {
		t.Fatal("classic identity accepted")
	}
	if _, err := Recipients(strings.NewReader("garbage")); err == nil {
		t.Fatal("garbage identity accepted")
	}
	if err := Decrypt(&bytes.Buffer{}, strings.NewReader("x"), strings.NewReader("garbage")); err == nil {
		t.Fatal("garbage identity file accepted")
	}
	_, id := keypair(t)
	if err := Decrypt(&bytes.Buffer{}, strings.NewReader("not age"), strings.NewReader(id)); err == nil {
		t.Fatal("non-age input accepted")
	}
}
