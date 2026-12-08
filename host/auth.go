package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"sync"
	"time"
)

// ---- PIN / ペアリング -------------------------------------------------

var (
	authMu     sync.Mutex
	curPIN     string
	pinMade    time.Time
	failCount  int
	lockUntil  time.Time
	pairs      = map[string]*pairReq{}
	nonces     = map[string]time.Time{}
	pairBusy   bool
	pairedHook func()
)

type pairReq struct {
	cn, sn, name string
	created      time.Time
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func newPIN() {
	authMu.Lock()
	defer authMu.Unlock()
	newPINLocked()
}

func newPINLocked() {
	n, _ := rand.Int(rand.Reader, big.NewInt(10000))
	curPIN = fmt.Sprintf("%04d", n.Int64())
	pinMade = time.Now()
	failCount = 0
}

func getPIN() string {
	authMu.Lock()
	defer authMu.Unlock()
	if time.Since(pinMade) > 10*time.Minute {
		newPINLocked()
	}
	return curPIN
}

func hmacHex(key []byte, msg string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msg))
	return hex.EncodeToString(m.Sum(nil))
}

func hmacBytes(key []byte, msg string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msg))
	return m.Sum(nil)
}

func eqHex(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func readJSON(r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(nil, r.Body, 256*1024)
	return json.NewDecoder(r.Body).Decode(v)
}

// POST /api/pair/start {name, cn}  -> {id, sn}
func handlePairStart(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name, CN string }
	if readJSON(r, &in) != nil || in.CN == "" {
		writeJSON(w, 400, map[string]string{"error": "bad request"})
		return
	}
	authMu.Lock()
	defer authMu.Unlock()
	if time.Now().Before(lockUntil) {
		writeJSON(w, 429, map[string]string{"error": "しばらく待ってからやり直してください"})
		return
	}
	for k, p := range pairs {
		if time.Since(p.created) > 2*time.Minute {
			delete(pairs, k)
		}
	}
	id := randHex(8)
	name := in.Name
	if len(name) > 40 {
		name = name[:40]
	}
	if name == "" {
		name = "iPad"
	}
	pairs[id] = &pairReq{cn: in.CN, sn: randHex(16), name: name, created: time.Now()}
	writeJSON(w, 200, map[string]string{"id": id, "sn": pairs[id].sn})
}

// POST /api/pair/finish {id, proof} -> {deviceId, enc}
func handlePairFinish(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID, Proof string }
	if readJSON(r, &in) != nil {
		writeJSON(w, 400, map[string]string{"error": "bad request"})
		return
	}
	authMu.Lock()
	if time.Now().Before(lockUntil) {
		authMu.Unlock()
		writeJSON(w, 429, map[string]string{"error": "しばらく待ってからやり直してください"})
		return
	}
	p := pairs[in.ID]
	if p == nil || time.Since(p.created) > 2*time.Minute {
		authMu.Unlock()
		writeJSON(w, 400, map[string]string{"error": "時間切れです。最初からやり直してください"})
		return
	}
	if pairBusy {
		authMu.Unlock()
		writeJSON(w, 409, map[string]string{"error": "別の登録を処理中です"})
		return
	}
	pin := curPIN
	want := hmacHex([]byte(pin), "p"+p.cn+p.sn)
	if !eqHex(want, in.Proof) {
		failCount++
		if failCount >= 5 {
			lockUntil = time.Now().Add(60 * time.Second)
			newPINLocked()
			delete(pairs, in.ID)
			authMu.Unlock()
			writeJSON(w, 429, map[string]string{"error": "間違いが続いたため60秒ロックしました。PCの新しいPINを確認してください"})
			return
		}
		left := 5 - failCount
		authMu.Unlock()
		writeJSON(w, 403, map[string]string{"error": fmt.Sprintf("PINが違います(残り%d回)", left)})
		return
	}
	pairBusy = true
	delete(pairs, in.ID)
	authMu.Unlock()

	log.Printf("ペアリング要求: %s (PCで承認を待っています)", p.name)
	ok := askApprove(p.name)

	authMu.Lock()
	pairBusy = false
	if !ok {
		authMu.Unlock()
		writeJSON(w, 403, map[string]string{"error": "PC側で拒否されました"})
		return
	}
	newPINLocked()
	authMu.Unlock()

	secret := make([]byte, 32)
	_, _ = rand.Read(secret)
	dev := Device{ID: randHex(8), Name: p.name, Secret: hex.EncodeToString(secret), Created: time.Now().Unix()}
	cfgMu.Lock()
	cfg.Devices = append(cfg.Devices, dev)
	saveConfigLocked()
	cfgMu.Unlock()

	ks := hmacBytes([]byte(pin), "k"+p.cn+p.sn)
	enc := make([]byte, 32)
	for i := range enc {
		enc[i] = secret[i] ^ ks[i]
	}
	log.Printf("登録しました: %s", p.name)
	writeJSON(w, 200, map[string]string{"deviceId": dev.ID, "enc": hex.EncodeToString(enc)})
}

// GET /api/challenge -> {sn}
func handleChallenge(w http.ResponseWriter, r *http.Request) {
	authMu.Lock()
	defer authMu.Unlock()
	for k, t := range nonces {
		if time.Since(t) > 30*time.Second {
			delete(nonces, k)
		}
	}
	sn := randHex(16)
	nonces[sn] = time.Now()
	writeJSON(w, 200, map[string]string{"sn": sn})
}

func useNonce(sn string) bool {
	authMu.Lock()
	defer authMu.Unlock()
	t, ok := nonces[sn]
	if !ok || time.Since(t) > 30*time.Second {
		return false
	}
	delete(nonces, sn)
	return true
}

func offerMAC(secretHex, sn, cn, sdp string) string {
	key, _ := hex.DecodeString(secretHex)
	return hmacHex(key, "o"+sn+cn+sdp)
}

func answerMAC(secretHex, sn, cn, sdp string) string {
	key, _ := hex.DecodeString(secretHex)
	return hmacHex(key, "a"+sn+cn+sdp)
}
