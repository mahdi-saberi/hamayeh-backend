package main

import (
	"fmt"
	"html/template"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func fixture(t *testing.T) *server {
	t.Helper()
	db, e := openDB(filepath.Join(t.TempDir(), "test.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	_, e = db.Exec("INSERT INTO groups(id,title,max_active) VALUES('-1','test',100),('-2','other',100); INSERT INTO cycles(group_id,number) VALUES('-1',1),('-2',1)")
	if e != nil {
		t.Fatal(e)
	}
	return &server{db: db}
}
func act(t *testing.T, s *server, q request) response {
	t.Helper()
	if q.Group == "" {
		q.Group = "-1"
	}
	if q.User == "" {
		q.User = "1"
	}
	q.Name = q.User
	r, e := s.action(q)
	if e != nil {
		t.Fatal(e)
	}
	return r
}
func TestMixedAndConcurrent(t *testing.T) {
	s := fixture(t)
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, e := s.action(request{Action: "reserve", Group: "-1", User: fmt.Sprint(i), Name: "reader", Kind: "juz", Number: 1, Cycle: 1, ID: 0, Event: fmt.Sprint(i)})
			if e != nil {
				t.Error(e)
			}
		}(i)
	}
	wg.Wait()
	r := act(t, s, request{Action: "status"})
	if len(r.Entries) != 1 || r.Read != 0 {
		t.Fatalf("%+v", r)
	}
	for _, k := range []string{"hizb", "page"} {
		r = act(t, s, request{Action: "list", Kind: k})
		for _, o := range r.Options {
			if o.Start < boundaries["juz"][1] {
				t.Fatal("overlap", o)
			}
		}
	}
	r = act(t, s, request{Action: "status", Group: "-2"})
	if r.Reserved != 0 {
		t.Fatal("groups overlap")
	}
}
func TestCompleteAndReplay(t *testing.T) {
	s := fixture(t)
	for i := 1; i <= 30; i++ {
		q := request{Action: "reserve", Kind: "juz", Number: i, Cycle: 1, ID: boundaries["juz"][i-1], Event: fmt.Sprintf("reserve-%d", i)}
		act(t, s, q)
		act(t, s, q)
		r := act(t, s, request{Action: "mine"})
		var id int
		for _, v := range r.Entries {
			if v.Number == i {
				id = v.ID
			}
		}
		if id == 0 {
			t.Fatal("claim not found")
		}
		act(t, s, request{Action: "read", User: "other", ID: id})
		act(t, s, request{Action: "read", ID: id, Event: fmt.Sprintf("read-%d", i)})
	}
	r := act(t, s, request{Action: "status"})
	if r.Cycle != 2 || r.Completed != 1 || r.Read != 0 {
		t.Fatalf("%+v", r)
	}
	act(t, s, request{Action: "reserve", Kind: "juz", Number: 1, Cycle: 1, ID: 0})
	r = act(t, s, request{Action: "status"})
	if r.Reserved != 0 {
		t.Fatal("stale claim")
	}
	var n int
	s.db.QueryRow("SELECT count(*) FROM outbox").Scan(&n)
	if n != 1 {
		t.Fatalf("outbox=%d", n)
	}
}
func TestPartialPageCoverage(t *testing.T) {
	for _, kind := range []string{"juz", "hizb"} {
		for i := 1; i < len(boundaries[kind])-1; i++ {
			a, z := boundaries[kind][i-1], boundaries[kind][i]
			entries := []entry{{Start: a, End: z}}
			options := available("page", entries)
			for _, o := range options {
				if o.Start < z && o.End > a || o.Start >= o.End {
					t.Fatal("bad gap", o)
				}
			}
		}
	}
}
func TestCancel(t *testing.T) {
	s := fixture(t)
	act(t, s, request{Action: "reserve", Kind: "page", Number: 1, Cycle: 1, ID: 0})
	r := act(t, s, request{Action: "mine"})
	act(t, s, request{Action: "cancel", ID: r.Entries[0].ID})
	r = act(t, s, request{Action: "list", Kind: "page"})
	if r.Options[0].Number != 1 {
		t.Fatal("not released")
	}
}

func TestAdminAndAPI(t *testing.T) {
	s := fixture(t)
	s.botKey = "key-123456789012345678901234"
	s.adminPassword = "password-123456"
	s.ui = template.Must(template.New("admin").Funcs(template.FuncMap{"pct": func(n int) string { return fmt.Sprintf("%.1f", float64(n)*100/total) }, "label": label, "free": func(a, b int) int { return total - a - b }}).Parse(adminHTML))
	r := httptest.NewRequest("GET", "/?group=-1", nil)
	r.SetBasicAuth("admin", s.adminPassword)
	w := httptest.NewRecorder()
	s.admin(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "ختم شماره 1") || strings.Contains(w.Body.String(), "ZgotmplZ") {
		t.Fatalf("admin failed: %d %s", w.Code, w.Body.String())
	}
	apiReq := httptest.NewRequest("POST", "/api/action", strings.NewReader(`{"Action":"reserve","Group":"-1","User":"42","Name":"test","Kind":"juz","Number":1,"Cycle":1,"ID":0}`))
	apiReq.Header.Set("Authorization", "Bearer "+s.botKey)
	apiRes := httptest.NewRecorder()
	s.api(apiRes, apiReq)
	if apiRes.Code != 200 || !strings.Contains(apiRes.Body.String(), "رزرو شد") {
		t.Fatalf("API failed: %d %s", apiRes.Code, apiRes.Body.String())
	}
}
