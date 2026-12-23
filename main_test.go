package main

import (
	"fmt"
	"encoding/json"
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
	if n != 61 {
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

func TestSurahDisplayLabels(t *testing.T) {
	cases := []struct {
		kind string
		n int
		want string
	}{
		{"page", 1, "صفحه 1 (فاتحه، آیات 1 تا 7)"},
		{"page", 2, "صفحه 2 (بقره، آیات 1 تا 5)"},
		{"juz", 9, "جزء 9 (اعراف، آیه 88 تا انفال، آیه 40)"},
		{"juz", 14, "جزء 14 (حجر، آیه 1 تا نحل، آیه 128)"},
	}
	for _, c := range cases {
		b := boundaries[c.kind]
		if got := label(c.kind, c.n, b[c.n-1], b[c.n]); got != c.want {
			t.Errorf("label = %q; want %q", got, c.want)
		}
	}
	for i, n := range surahNames {
		got, verse := reference(boundaries["sura"][i])
		if n == "" || got != n || verse != 1 {
			t.Errorf("invalid surah mapping at %d: %s %d", i+1, got, verse)
		}
	}
	if got := label("page", 1, 0, 1); got != "صفحه 1 (فاتحه، آیه 1)" {
		t.Errorf("single verse: %s", got)
	}
	if name, verse := reference(total-1); name != "ناس" || verse != 6 {
		t.Errorf("last verse: %s %d", name, verse)
	}
}

func TestGroupNotificationPreferences(t *testing.T) {
	s:=fixture(t)
	if _,err:=s.db.Exec("INSERT INTO group_bot_state(group_id,notify_reserve,notify_read,notify_cancel) VALUES('-1',0,1,1)");err!=nil{t.Fatal(err)}
	act(t,s,request{Action:"reserve",Kind:"page",Number:1,Cycle:1,ID:0,Event:"r"})
	r:=act(t,s,request{Action:"mine"})
	if len(r.Entries)!=1{t.Fatal("reserve missing")}
	act(t,s,request{Action:"cancel",ID:r.Entries[0].ID,Event:"c"})
	act(t,s,request{Action:"cancel",ID:r.Entries[0].ID,Event:"c"})
	var n int
	if err:=s.db.QueryRow("SELECT count(*) FROM outbox").Scan(&n);err!=nil||n!=1{t.Fatalf("announcement count=%d, err=%v",n,err)}
}

func TestDashboardStateRoundTrip(t *testing.T) {
	s:=fixture(t)
	s.botKey="key-123456789012345678901234"
	act(t,s,request{Action:"reserve",Kind:"page",Number:1,Cycle:1,ID:0})
	body:=`{"Group":"-1","MessageID":"83","Digest":"`+strings.Repeat("a",64)+`","Pinned":true}`
	r:=httptest.NewRequest("POST","/api/dashboard",strings.NewReader(body))
	r.Header.Set("Authorization","Bearer "+s.botKey)
	w:=httptest.NewRecorder()
	s.saveDashboard(w,r)
	if w.Code!=204{t.Fatalf("save: %d %s",w.Code,w.Body.String())}
	r=httptest.NewRequest("GET","/api/dashboards",nil)
	r.Header.Set("Authorization","Bearer "+s.botKey)
	w=httptest.NewRecorder()
	s.botDashboards(w,r)
	var ds []dashboardState
	if err:=json.Unmarshal(w.Body.Bytes(),&ds);err!=nil ||len(ds)!=2 {t.Fatalf("dashboards: %s (%v)",w.Body.String(),err)}
	found:=false
	for _,d:=range ds{if d.Group=="-1"{found=true;if d.Cycle!=1||d.Reserved!=7||d.MessageID!="83"||!d.Pinned{t.Fatalf("invalid state %+v",d)}}}
	if !found{t.Fatal("dashboard missing")}
}

func TestReaderClaimOwner(t *testing.T) {
 s:=fixture(t)
 r:=act(t,s,request{Action:"reserve",Kind:"page",Number:1,Cycle:1,ID:0})
 if r.ReaderID==0||len(r.ReaderPages)!=1||r.ReaderPages[0].Page!=1||r.ReaderPages[0].Partial{t.Fatalf("bad reading range %+v",r)}
 q:=act(t,s,request{Action:"reader",ID:r.ReaderID,User:"other"})
 if q.ReaderID!=0{t.Fatal("other user accessed claim")}
 q=act(t,s,request{Action:"reader",ID:r.ReaderID})
 if q.ReaderID!=r.ReaderID||len(q.ReaderPages)!=1{t.Fatal("owner reading range missing")}
}
func TestReaderRanges(t *testing.T) {
 p:=readerPages(1,8)
 if len(p)!=2||p[0].Page!=1||p[0].Start!=1||p[0].End!=7||!p[0].Partial||p[1].Page!=2||p[1].Start!=7||p[1].End!=8{t.Fatalf("bad range %+v",p)}
 w:=httptest.NewRecorder()
 readerWeb(w,httptest.NewRequest("GET","/read?page=1&start=1&end=3",nil))
 if w.Code!=200||!strings.Contains(w.Body.String(),"audio/ayah/001002.mp3")||!strings.Contains(w.Body.String(),"audio/ayah/001003.mp3")||strings.Contains(w.Body.String(),"audio/page/1.mp3"){t.Fatalf("bad partial reader %d %s",w.Code,w.Body.String())}
 w=httptest.NewRecorder()
 readerWeb(w,httptest.NewRequest("GET","/read?page=1&start=0&end=8",nil))
 if w.Code!=400{t.Fatalf("invalid range accepted: %d",w.Code)}
}
