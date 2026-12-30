package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
)

type Info struct {
	Where    string `json:"where"`
	When     string `json:"when"`
	Notes    string `json:"notes"`
	Expected int    `json:"expected"` // nombre prévu tant que tout le monde n'a pas répondu
}

type Guest struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"` // oui | peutetre | non
	Count  int    `json:"count"`  // personnes, soi compris
	Sleep  bool   `json:"sleep"`
	Seats  int    `json:"seats"` // places libres en voiture
	Diet   string `json:"diet"`
}

type Item struct {
	ID      string         `json:"id"`
	Cat     string         `json:"cat"`
	Name    string         `json:"name"`
	Unit    string         `json:"unit"`
	Qty     float64        `json:"qty"`
	PerHead bool           `json:"perHead"` // Qty est par personne
	Claims  map[string]int `json:"claims"`  // id invité -> quantité amenée
}

type State struct {
	V      int     `json:"v"`
	Next   int     `json:"next"`
	Info   Info    `json:"info"`
	Guests []Guest `json:"guests"`
	Items  []Item  `json:"items"`
}

type Op struct {
	Op    string `json:"op"`
	ID    string `json:"id"`
	Guest Guest  `json:"guest"`
	Item  Item   `json:"item"`
	Info  Info   `json:"info"`
	Who   string `json:"who"`
	N     int    `json:"n"`
}

type userErr string

func (e userErr) Error() string { return string(e) }

// Store garde l'état sérialisé. Une modification part d'une copie, et ne
// remplace l'état qu'une fois écrite sur le disque.
type Store struct {
	mu   sync.Mutex
	path string
	raw  []byte
	v    int
}

func Open(path string) (*Store, error) {
	s := &Store{path: path}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
		return s, s.commit(seed())
	}
	if err != nil {
		return nil, err
	}
	var st State
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, fmt.Errorf("%s est abîmé, je n'y touche pas : %w", path, err)
	}
	s.raw, s.v = b, st.V
	return s, nil
}

func (s *Store) Get() ([]byte, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.raw, s.v
}

func (s *Store) Do(op Op) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var st State
	if err := json.Unmarshal(s.raw, &st); err != nil {
		return nil, err
	}
	if err := st.apply(op); err != nil {
		return nil, err
	}
	st.V++
	if err := s.commit(st); err != nil {
		return nil, err
	}
	return s.raw, nil
}

// commit écrit à côté puis renomme : une coupure de courant ne casse pas le fichier.
func (s *Store) commit(st State) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, s.path)
	}
	if err != nil {
		return err
	}
	s.raw, s.v = b, st.V
	return nil
}

func (st *State) newID(prefix string) string {
	st.Next++
	return prefix + strconv.Itoa(st.Next)
}

func text(v string, max int) string {
	r := []rune(strings.TrimSpace(v))
	if len(r) > max {
		r = r[:max]
	}
	return string(r)
}

func clamp(n, lo, hi int) int { return min(max(n, lo), hi) }

func (st *State) guest(id string) int {
	return slices.IndexFunc(st.Guests, func(g Guest) bool { return g.ID == id })
}

func (st *State) item(id string) int {
	return slices.IndexFunc(st.Items, func(i Item) bool { return i.ID == id })
}

func (st *State) dropClaims(guestID string) {
	for i := range st.Items {
		delete(st.Items[i].Claims, guestID)
	}
}

func (st *State) apply(op Op) error {
	switch op.Op {
	case "guest": // création sans id, modification avec
		g := op.Guest
		g.Name, g.Diet = text(g.Name, 30), text(g.Diet, 120)
		if g.Name == "" {
			return userErr("Il faut un prénom")
		}
		if g.Status != "peutetre" && g.Status != "non" {
			g.Status = "oui"
		}
		g.Count, g.Seats = clamp(g.Count, 1, 20), clamp(g.Seats, 0, 20)
		same := slices.IndexFunc(st.Guests, func(o Guest) bool { return strings.EqualFold(o.Name, g.Name) })
		if same >= 0 && st.Guests[same].ID != g.ID {
			return userErr("Ce prénom est déjà pris, ajoute une initiale")
		}
		if g.ID == "" {
			if len(st.Guests) >= 200 {
				return userErr("La liste des invités est pleine")
			}
			g.ID = st.newID("g")
			st.Guests = append(st.Guests, g)
			return nil
		}
		i := st.guest(g.ID)
		if i < 0 {
			return userErr("Cette personne n'est plus dans la liste")
		}
		st.Guests[i] = g
		if g.Status == "non" { // ce qu'elle amenait redevient manquant
			st.dropClaims(g.ID)
		}

	case "guest.del":
		if i := st.guest(op.ID); i >= 0 {
			st.Guests = slices.Delete(st.Guests, i, i+1)
			st.dropClaims(op.ID)
		}

	case "item": // Who + N : la personne qui l'ajoute l'amène aussi
		it := op.Item
		it.Name, it.Unit, it.Cat = text(it.Name, 60), text(it.Unit, 20), text(it.Cat, 20)
		if it.Name == "" {
			return userErr("Il faut un nom")
		}
		if !slices.Contains([]string{"boire", "manger", "matos", "apres"}, it.Cat) {
			it.Cat = "matos"
		}
		if !(it.Qty > 0 && it.Qty <= 999) {
			return userErr("La quantité doit être entre 0 et 999")
		}
		it.Qty = math.Round(it.Qty*100) / 100
		if it.Qty == 0 {
			it.Qty = 0.01
		}
		if it.ID != "" {
			i := st.item(it.ID)
			if i < 0 {
				return userErr("Quelqu'un a supprimé cette ligne entre-temps")
			}
			it.Claims = st.Items[i].Claims
			st.Items[i] = it
			return nil
		}
		if len(st.Items) >= 300 {
			return userErr("La liste est pleine")
		}
		it.ID, it.Claims = st.newID("i"), map[string]int{}
		st.Items = append(st.Items, it)
		if op.N > 0 {
			return st.claim(it.ID, op.Who, op.N)
		}

	case "item.del":
		if i := st.item(op.ID); i >= 0 {
			st.Items = slices.Delete(st.Items, i, i+1)
		}

	case "claim":
		return st.claim(op.ID, op.Who, op.N)

	case "info":
		st.Info = Info{Where: text(op.Info.Where, 200), When: text(op.Info.When, 60),
			Notes: text(op.Info.Notes, 1000), Expected: clamp(op.Info.Expected, 1, 200)}

	default:
		return userErr("Action inconnue")
	}
	return nil
}

func (st *State) claim(itemID, who string, n int) error {
	i, g := st.item(itemID), st.guest(who)
	if i < 0 {
		return userErr("Quelqu'un a supprimé cette ligne entre-temps")
	}
	if g < 0 {
		return userErr("Dis d'abord qui tu es")
	}
	if n <= 0 {
		delete(st.Items[i].Claims, who)
		return nil
	}
	if st.Guests[g].Status == "non" {
		return userErr("Tu as répondu que tu ne venais pas")
	}
	if st.Items[i].Claims == nil {
		st.Items[i].Claims = map[string]int{}
	}
	st.Items[i].Claims[who] = min(n, 999)
	return nil
}

// seed : liste de départ, à élaguer. Les quantités par personne suivent le nombre d'invités.
func seed() State {
	st := State{V: 1, Info: Info{Expected: 10}, Guests: []Guest{}}
	for _, it := range []Item{
		{Cat: "boire", Name: "Champagne ou crémant", Unit: "bouteilles", Qty: 0.35, PerHead: true},
		{Cat: "boire", Name: "Bières", Unit: "canettes", Qty: 2, PerHead: true},
		{Cat: "boire", Name: "Vin", Unit: "bouteilles", Qty: 0.3, PerHead: true},
		{Cat: "boire", Name: "Jus et softs", Unit: "bouteilles", Qty: 0.4, PerHead: true},
		{Cat: "boire", Name: "Glaçons", Unit: "sacs", Qty: 0.2, PerHead: true},
		{Cat: "manger", Name: "Trucs d'apéro", Unit: "paquets", Qty: 0.5, PerHead: true},
		{Cat: "manger", Name: "Plat à partager", Unit: "plats", Qty: 0.25, PerHead: true},
		{Cat: "manger", Name: "Pain", Unit: "baguettes", Qty: 0.4, PerHead: true},
		{Cat: "manger", Name: "Plateau de fromages", Qty: 1},
		{Cat: "manger", Name: "Dessert", Unit: "desserts", Qty: 0.2, PerHead: true},
		{Cat: "matos", Name: "Enceinte", Qty: 1},
		{Cat: "matos", Name: "Verres", Unit: "verres", Qty: 2, PerHead: true},
		{Cat: "matos", Name: "Assiettes et couverts", Unit: "lots", Qty: 1, PerHead: true},
		{Cat: "matos", Name: "Tire-bouchon", Qty: 1},
		{Cat: "matos", Name: "Jeux", Unit: "jeux", Qty: 2},
		{Cat: "apres", Name: "Sacs poubelle", Unit: "rouleaux", Qty: 1},
		{Cat: "apres", Name: "Café et petit-déj", Qty: 1},
		{Cat: "apres", Name: "Doliprane", Unit: "boîtes", Qty: 1},
	} {
		it.ID, it.Claims = st.newID("i"), map[string]int{}
		st.Items = append(st.Items, it)
	}
	return st
}
