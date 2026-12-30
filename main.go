// Nouvel an : qui vient, qui amène quoi, et surtout ce qu'il manque.
// Un binaire, une page HTML embarquée, un fichier JSON. Aucune dépendance.
package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

//go:embed index.html
var page []byte

//go:embed neon.woff2
var font []byte

//go:embed code.html
var codePage []byte

func gz(b []byte) []byte {
	var buf bytes.Buffer
	w, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	w.Write(b)
	w.Close()
	return buf.Bytes()
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func newHandler(st *Store, code string) http.Handler {
	pageGz := gz(page)
	mux := http.NewServeMux()

	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Vary", "Accept-Encoding")
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			w.Header().Set("Content-Encoding", "gzip")
			w.Write(pageGz)
			return
		}
		w.Write(page)
	})

	mux.HandleFunc("GET /neon.woff2", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "font/woff2")
		w.Header().Set("Cache-Control", "public, max-age=604800")
		w.Write(font)
	})

	// ?v=N : 204 si le client est déjà à jour, donc l'actualisation ne coûte presque rien.
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) {
		b, v := st.Get()
		if r.URL.Query().Get("v") == strconv.Itoa(v) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		sendJSON(w, b)
	})

	mux.HandleFunc("POST /api/op", func(w http.ResponseWriter, r *http.Request) {
		// Exiger du JSON empêche un autre site de poster un formulaire à notre place.
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			http.Error(w, "JSON attendu", http.StatusUnsupportedMediaType)
			return
		}
		var op Op
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&op); err != nil {
			http.Error(w, "Requête illisible", http.StatusBadRequest)
			return
		}
		b, err := st.Do(op)
		var ue userErr
		if errors.As(err, &ue) {
			http.Error(w, ue.Error(), http.StatusBadRequest)
			return
		}
		if err != nil {
			log.Print("sauvegarde : ", err)
			http.Error(w, "Impossible d'enregistrer sur le serveur", http.StatusInternalServerError)
			return
		}
		sendJSON(w, b)
	})

	if code == "" {
		return mux
	}
	return guard(mux, code)
}

func sendJSON(w http.ResponseWriter, b []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
}

// guard protège l'appli par un code commun : lien /?code=XXX, puis cookie.
func guard(next http.Handler, code string) http.Handler {
	sum := sha256.Sum256([]byte("nouvel-an:" + code))
	token := hex.EncodeToString(sum[:])
	same := func(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("na"); err == nil && same(c.Value, token) {
			next.ServeHTTP(w, r)
			return
		}
		given := r.URL.Query().Get("code")
		if given != "" && same(given, code) {
			http.SetCookie(w, &http.Cookie{Name: "na", Value: token, Path: "/", MaxAge: 90 * 86400,
				HttpOnly: true, SameSite: http.SameSiteLaxMode})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		if given != "" {
			time.Sleep(700 * time.Millisecond) // freine les essais en série
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.Error(w, "Code requis, recharge la page", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		io.Copy(w, bytes.NewReader(codePage))
	})
}

func main() {
	st, err := Open(filepath.Join(env("DATA_DIR", "/data"), "nouvel-an.json"))
	if err != nil {
		log.Fatal(err)
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, os.Interrupt)
	go func() { <-stop; st.mu.Lock(); os.Exit(0) }() // attend la fin d'une écriture en cours

	addr := ":" + env("PORT", "8000")
	log.Print("à l'écoute sur ", addr)
	srv := &http.Server{Addr: addr, Handler: newHandler(st, os.Getenv("CODE")),
		ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
