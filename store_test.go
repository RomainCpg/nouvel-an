package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func do(t *testing.T, s *Store, op Op) State {
	t.Helper()
	b, err := s.Do(op)
	if err != nil {
		t.Fatal(err)
	}
	var st State
	json.Unmarshal(b, &st)
	return st
}

func TestParcours(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d", "x.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	st := do(t, s, Op{Op: "guest", Guest: Guest{Name: " Léa "}})
	lea := st.Guests[0]
	if lea.Name != "Léa" || lea.Status != "oui" || lea.Count != 1 {
		t.Fatalf("invité : %+v", lea)
	}
	if _, err := s.Do(Op{Op: "guest", Guest: Guest{Name: "LÉA"}}); err == nil {
		t.Fatal("doublon accepté")
	}
	item := st.Items[0].ID
	if st = do(t, s, Op{Op: "claim", ID: item, Who: lea.ID, N: 3}); st.Items[0].Claims[lea.ID] != 3 {
		t.Fatal("prise non enregistrée")
	}
	// Modifier la ligne ne perd pas qui amène quoi.
	it := st.Items[0]
	it.Qty, it.Claims = 5, nil
	if st = do(t, s, Op{Op: "item", Item: it}); st.Items[0].Claims[lea.ID] != 3 {
		t.Fatal("prise perdue à la modification")
	}
	// Relecture depuis le disque.
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	lea.Status = "non"
	if st = do(t, s, Op{Op: "guest", Guest: lea}); len(st.Items[0].Claims) != 0 {
		t.Fatal("un absent amène encore quelque chose")
	}
	if _, err := s.Do(Op{Op: "claim", ID: item, Who: lea.ID, N: 1}); err == nil {
		t.Fatal("prise par un absent acceptée")
	}
}

func TestApportLibre(t *testing.T) {
	s, _ := Open(filepath.Join(t.TempDir(), "x.json"))
	st := do(t, s, Op{Op: "guest", Guest: Guest{Name: "Tom"}})
	tom, n := st.Guests[0].ID, len(st.Items)
	if _, err := s.Do(Op{Op: "item", Item: Item{Name: "Tarte"}}); err == nil {
		t.Fatal("apport libre sans personne accepté")
	}
	st = do(t, s, Op{Op: "item", Item: Item{Name: "Tarte"}, Who: tom})
	if len(st.Items) != n+1 || st.Items[n].Claims[tom] != 1 {
		t.Fatalf("apport libre : %+v", st.Items)
	}
	if st = do(t, s, Op{Op: "guest.del", ID: tom}); len(st.Items) != n {
		t.Fatal("apport orphelin conservé")
	}
}

func TestMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.json")
	os.WriteFile(path, []byte(`{"v":7,"next":9,"info":{"expected":10},"guests":[{"id":"g1","name":"A","status":"oui","count":1}],
"items":[{"id":"i1","cat":"boire","name":"Vin","qty":1,"claims":{"g1":1}},{"id":"i2","name":"Pain","qty":1,"claims":{}},{"id":"i3","name":"Raclette","qty":1,"claims":{}}]}`), 0o644)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	var st State
	b, _ := s.Get()
	json.Unmarshal(b, &st)
	if len(st.Items) != 2 || st.Items[0].Name != "Vin" || st.Items[1].Name != "Raclette" || st.V != 8 {
		t.Fatalf("%+v", st)
	}
}

func TestFichierAbime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.json")
	os.WriteFile(path, []byte("{oups"), 0o644)
	if _, err := Open(path); err == nil {
		t.Fatal("fichier abîmé accepté")
	}
	if b, _ := os.ReadFile(path); string(b) != "{oups" {
		t.Fatal("fichier abîmé écrasé")
	}
}

func TestCode(t *testing.T) {
	s, _ := Open(filepath.Join(t.TempDir(), "x.json"))
	h := newHandler(s, "minuit")
	get := func(url string, c *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", url, nil)
		if c != nil {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if get("/api/state", nil).Code != 401 || get("/?code=non", nil).Code != 401 {
		t.Fatal("accès sans code")
	}
	w := get("/?code=minuit", nil)
	if w.Code != 303 || get("/api/state", w.Result().Cookies()[0]).Code != 200 {
		t.Fatal("bon code refusé")
	}
	if strings.Contains(w.Header().Get("Set-Cookie"), "minuit") {
		t.Fatal("code en clair dans le cookie")
	}
}
