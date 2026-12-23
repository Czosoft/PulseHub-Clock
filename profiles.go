package main

import (
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
)

type profile struct{ Name, Service, Region string }

func (p profile) valid() bool {
	if strings.TrimSpace(p.Name) == "" {
		return false
	}
	for _, v := range []string{p.Name, p.Service, p.Region} {
		if len(v) > 120 || strings.IndexFunc(v, unicode.IsControl) >= 0 {
			return false
		}
	}
	return true
}

func (p profile) apply(r *Row) {
	r.Name, r.Service, r.Region = p.Name, p.Service, p.Region
}

type profileStore struct {
	mu              sync.Mutex
	path            string
	defaults, edits map[string]profile
}

// Keep deployment defaults read-only. A missing file is a normal first run.
func (m *monitor) loadProfiles(path string) error {
	s := &m.profiles
	s.defaults = make(map[string]profile)
	edits := make(map[string]profile)
	data, err := os.ReadFile(path)
	if err == nil {
		if json.Unmarshal(data, &edits) != nil || edits == nil {
			return errors.New("invalid profiles.json")
		}
		for _, p := range edits {
			if !p.valid() {
				return errors.New("invalid device profile")
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	for i, r := range m.rows {
		id := key(r)
		s.defaults[id] = profile{r.Name, r.Service, r.Region}
		if p, ok := edits[id]; ok {
			p.apply(&m.rows[i])
		}
	}
	s.path, s.edits = path, edits
	return nil
}

func saveState(path string, edits any, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".clock-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err = tmp.Chmod(mode); err == nil {
		err = json.NewEncoder(tmp).Encode(edits)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (m *monitor) editProfile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("ip") + "/" + r.PathValue("domain")
	s := &m.profiles
	if s.path == "" {
		http.Error(w, "profiles unavailable", 503)
		return
	}
	p, ok := s.defaults[id]
	if !ok {
		http.NotFound(w, r)
		return
	}
	reset := r.Method == "DELETE"
	if !reset {
		var input profile
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || !input.valid() {
			http.Error(w, "invalid device profile", 400)
			return
		}
		p = profile{strings.TrimSpace(input.Name), strings.TrimSpace(input.Service), strings.TrimSpace(input.Region)}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := maps.Clone(s.edits)
	if reset {
		delete(next, id)
	} else {
		next[id] = p
	}
	if err := saveState(s.path, next, 0600); err != nil {
		http.Error(w, "profile write failed", 500)
		return
	}
	s.edits = next
	m.mu.Lock()
	for i, row := range m.rows {
		if key(row) == id {
			p.apply(&m.rows[i])
			break
		}
	}
	m.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(p)
}
