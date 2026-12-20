//go:build integration

package tests

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"testing"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"

	"dtros.panel/backend/internal/auth"
)

// 合成一个本地测试认证器的有效 WebAuthn 响应，走完整的 RP、来源和签名验证。
func TestPasskey(t *testing.T) {
	c := setup(t)
	pw := rand.Text()
	email := "key@example.test"
	c.register(t, email, pw)
	user := c.login(t, email, pw, "")
	c.call(t, "POST", "auth/google/begin", "", nil, 503)
	begin := func(path, token string) (string, string) {
		var data struct {
			Challenge string
			Options   struct {
				PublicKey struct{ Challenge string } `json:"publicKey"`
			}
		}
		requireOK(t, json.Unmarshal(c.call(t, "POST", path, token, nil, 200), &data))
		return data.Challenge, data.Options.PublicKey.Challenge
	}
	handle, challenge := begin("user/passkey/begin", user.Access)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	requireOK(t, err)
	key, err := webauthncbor.Marshal(map[int]any{1: 1, 3: -8, -1: 6, -2: []byte(public)})
	requireOK(t, err)
	enc := base64.RawURLEncoding.EncodeToString
	rp := sha256.Sum256([]byte("localhost"))
	id := make([]byte, 32)
	rand.Read(id)
	authData := append(rp[:], 0x45, 0, 0, 0, 0)
	authData = append(authData, make([]byte, 16)...)
	authData = binary.BigEndian.AppendUint16(authData, 32)
	authData = append(authData, id...)
	authData = append(authData, key...)
	attestation, err := webauthncbor.Marshal(body{"authData": authData, "fmt": "none", "attStmt": body{}})
	requireOK(t, err)
	clientData := func(operation, challenge string) []byte {
		data, err := json.Marshal(body{"type": operation, "origin": "http://localhost", "challenge": challenge})
		requireOK(t, err)
		return data
	}
	credential := body{"type": "public-key", "id": enc(id), "rawId": enc(id), "response": body{
		"clientDataJSON": enc(clientData("webauthn.create", challenge)), "attestationObject": enc(attestation)}}
	c.call(t, "POST", "user/passkey/finish", user.Access, body{"challenge": handle, "credential": credential, "password": pw}, 200)
	var links []auth.IdentityInfo
	requireOK(t, json.Unmarshal(c.call(t, "GET", "user/identities", user.Access, nil, 200), &links))
	if len(links) != 1 {
		t.Fatal("passkey not bound")
	}
	var uid auth.ID
	requireOK(t, c.pool.QueryRow(t.Context(), "SELECT id FROM users").Scan(&uid))
	handle, challenge = begin("auth/passkey/begin", "")
	data := clientData("webauthn.get", challenge)
	hash := sha256.Sum256(data)
	assertion := append(rp[:], 0x05, 0, 0, 0, 1)
	signature := ed25519.Sign(private, append(assertion, hash[:]...))
	credential["response"] = body{"clientDataJSON": enc(data), "authenticatorData": enc(assertion), "signature": enc(signature), "userHandle": enc(uid.Bytes[:])}
	request := body{"challenge": handle, "credential": credential}
	c.call(t, "POST", "auth/passkey/finish", "", request, 200)
	c.call(t, "POST", "auth/passkey/finish", "", request, 401)
	c.call(t, "POST", "user/identities/unlink", user.Access, body{"password": pw, "identity_id": links[0].ID}, 200)
}
