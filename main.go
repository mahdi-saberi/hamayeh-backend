package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"hamayeh/backend/internal/balebot"

	_ "github.com/mattn/go-sqlite3"
)

//go:embed quran.json
var quranJSON []byte

//go:embed admin.html
var adminHTML string

//go:embed internal/balebot/art/devotional_lantern.jpg
var adminHeaderJPEG []byte

const total = 6236

var boundaries map[string][]int
var labels = map[string]string{"juz": "جزء", "hizb": "حزب", "page": "صفحه"}

type server struct {
	db                    *sql.DB
	botKey, adminPassword string
	ui                    *template.Template
}
type request struct {
	Action, Group, User, Name, Kind, Event string
	Number, Cycle, ID                      int
}
type option struct {
	Number, Start, End int
	Label              string
}
type entry struct {
	ID, Cycle, Number, Start, End int
	Name, Kind, Status, Label     string
	ExpiresAt int64
	Extended bool
}
type person struct {
	Name                    string
	Juz, Hizb, Page, Verses int
}
type response struct {
	Announcement string `json:",omitempty"`
	Message                          string
	Cycle, Read, Reserved, Completed int
	Options                          []option
	Entries                          []entry
	People                           []person
	UndoID int `json:",omitempty"`
	ExpiresAt int64 `json:",omitempty"`
	Extended bool `json:",omitempty"`
	ReaderID int `json:",omitempty"`
	ReaderPages []readerPage `json:",omitempty"`
}
type group struct {
	ID, Title string
	Limit int
	JuzHours,HizbHours,PageHours int
	Daily bool
	NotifyReserve, NotifyRead, NotifyCancel bool
	DashboardID string
	DashboardPinned bool
}
type pageData struct {
    TextFields []balebot.Field
    Saved bool
    PublicLink string
	Groups  []group
	Group   group
	Report  response
	History []response
	CSRF    string
	Deleted bool
}

const schema = `
CREATE TABLE IF NOT EXISTS bot_copy(key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS groups(id TEXT PRIMARY KEY,title TEXT NOT NULL, max_active INTEGER NOT NULL DEFAULT 5,daily INTEGER NOT NULL DEFAULT 1,last_daily TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS cycles(group_id TEXT NOT NULL REFERENCES groups(id),number INTEGER NOT NULL,started TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,completed TEXT,PRIMARY KEY(group_id,number));
CREATE TABLE IF NOT EXISTS claims(id INTEGER PRIMARY KEY AUTOINCREMENT,group_id TEXT NOT NULL,cycle INTEGER NOT NULL,user_id TEXT NOT NULL,name TEXT NOT NULL,kind TEXT NOT NULL,number INTEGER NOT NULL,start INTEGER NOT NULL,end INTEGER NOT NULL,status TEXT NOT NULL CHECK(status IN ('reserved','read','cancelled')),created TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,read_at TEXT,FOREIGN KEY(group_id,cycle) REFERENCES cycles(group_id,number),CHECK(start>=0 AND end<=6236 AND start<end));
CREATE INDEX IF NOT EXISTS claims_cycle ON claims(group_id,cycle,status,start,end);
CREATE INDEX IF NOT EXISTS claims_user ON claims(group_id,user_id,status);
CREATE TABLE IF NOT EXISTS events(id TEXT PRIMARY KEY,result TEXT NOT NULL,created TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP);
CREATE TABLE IF NOT EXISTS outbox(id INTEGER PRIMARY KEY AUTOINCREMENT,group_id TEXT NOT NULL,message TEXT NOT NULL,created TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP);
CREATE TABLE IF NOT EXISTS outbox_delete(id INTEGER PRIMARY KEY REFERENCES outbox(id) ON DELETE CASCADE,message_id TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS group_deadlines(group_id TEXT PRIMARY KEY REFERENCES groups(id) ON DELETE CASCADE,juz_hours INTEGER NOT NULL DEFAULT 168 CHECK(juz_hours BETWEEN 1 AND 720),hizb_hours INTEGER NOT NULL DEFAULT 72 CHECK(hizb_hours BETWEEN 1 AND 720),page_hours INTEGER NOT NULL DEFAULT 24 CHECK(page_hours BETWEEN 1 AND 720));
CREATE TABLE IF NOT EXISTS claim_deadlines(claim_id INTEGER PRIMARY KEY REFERENCES claims(id) ON DELETE CASCADE,expires_at INTEGER NOT NULL,duration_hours INTEGER NOT NULL,extended INTEGER NOT NULL DEFAULT 0,reminded INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS deadline_due ON claim_deadlines(expires_at);
CREATE TABLE IF NOT EXISTS outbox_private(id INTEGER PRIMARY KEY REFERENCES outbox(id) ON DELETE CASCADE,claim_id INTEGER NOT NULL REFERENCES claims(id) ON DELETE CASCADE,user_id TEXT NOT NULL,expires_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS group_bot_state(
 group_id TEXT PRIMARY KEY REFERENCES groups(id), message_id TEXT NOT NULL DEFAULT '',
 digest TEXT NOT NULL DEFAULT '', pinned INTEGER NOT NULL DEFAULT 0,
 notify_reserve INTEGER NOT NULL DEFAULT 0, notify_read INTEGER NOT NULL DEFAULT 0, notify_cancel INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS group_dashboard_media(group_id TEXT PRIMARY KEY REFERENCES groups(id),art_key TEXT NOT NULL DEFAULT '',old_message_id TEXT NOT NULL DEFAULT '');
CREATE TRIGGER IF NOT EXISTS no_overlap BEFORE INSERT ON claims WHEN NEW.status IN ('reserved','read') AND EXISTS(SELECT 1 FROM claims WHERE group_id=NEW.group_id AND cycle=NEW.cycle AND status IN ('reserved','read') AND start<NEW.end AND end>NEW.start) BEGIN SELECT RAISE(ABORT,'overlap'); END;
BEGIN IMMEDIATE;
CREATE TABLE IF NOT EXISTS bot_migrations(name TEXT PRIMARY KEY);
UPDATE group_bot_state SET notify_reserve=0, notify_read=0
 WHERE NOT EXISTS (SELECT 1 FROM bot_migrations WHERE name='quiet_v1');
INSERT OR IGNORE INTO bot_migrations(name) VALUES('quiet_v1');
COMMIT;
`

func init() {
	if err := json.Unmarshal(quranJSON, &boundaries); err != nil {
		panic(err)
	}
	for k, n := range map[string]int{"sura": 114, "juz": 30, "hizb": 120, "page": 604} {
		b := boundaries[k]
		if len(b) != n+1 || b[0] != 0 || b[n] != total {
			panic("invalid Quran metadata")
		}
		for i := 1; i < len(b); i++ {
			if b[i] <= b[i-1] {
				panic("invalid boundaries")
			}
		}
	}
}
func env(k, v string) string {
	if x := os.Getenv(k); x != "" {
		return x
	}
	return v
}
func equal(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
// Surah names in canonical mushaf order; Persian spelling for the UI.
var surahNames = [114]string{
	"فاتحه", "بقره", "آل عمران", "نساء", "مائده", "انعام",
	"اعراف", "انفال", "توبه", "یونس", "هود", "یوسف",
	"رعد", "ابراهیم", "حجر", "نحل", "اسراء", "کهف",
	"مریم", "طه", "انبیاء", "حج", "مؤمنون", "نور",
	"فرقان", "شعراء", "نمل", "قصص", "عنکبوت", "روم",
	"لقمان", "سجده", "احزاب", "سبأ", "فاطر", "یس",
	"صافات", "ص", "زمر", "غافر", "فصلت", "شوری",
	"زخرف", "دخان", "جاثیه", "احقاف", "محمد", "فتح",
	"حجرات", "ق", "ذاریات", "طور", "نجم", "قمر",
	"رحمن", "واقعه", "حدید", "مجادله", "حشر", "ممتحنه",
	"صف", "جمعه", "منافقون", "تغابن", "طلاق", "تحریم",
	"ملک", "قلم", "حاقه", "معارج", "نوح", "جن",
	"مزمل", "مدثر", "قیامت", "انسان", "مرسلات", "نبأ",
	"نازعات", "عبس", "تکویر", "انفطار", "مطففین", "انشقاق",
	"بروج", "طارق", "اعلی", "غاشیه", "فجر", "بلد",
	"شمس", "لیل", "ضحی", "شرح", "تین", "علق",
	"قدر", "بینه", "زلزال", "عادیات", "قارعه", "تکاثر",
	"عصر", "همزه", "فیل", "قریش", "ماعون", "کوثر",
	"کافرون", "نصر", "مسد", "اخلاص", "فلق", "ناس",
}

func reference(i int) (string, int) {
	b := boundaries["sura"]
	s := sort.Search(len(b), func(j int) bool { return b[j] > i }) - 1
	return surahNames[s], i-b[s]+1
}
func label(k string, n, a, b int) string {
	first, start := reference(a)
	last, end := reference(b-1)
	if first == last {
		if start == end {
			return fmt.Sprintf("%s %d (%s، آیه %d)", labels[k], n, first, start)
		}
		return fmt.Sprintf("%s %d (%s، آیات %d تا %d)", labels[k], n, first, start, end)
	}
	return fmt.Sprintf("%s %d (%s، آیه %d تا %s، آیه %d)", labels[k], n, first, start, last, end)
}
func announcementLabel(kind string, num, start, end int) string {
	b:=boundaries[kind]
	if num>0 && num<len(b) && (start!=b[num-1] || end!=b[num]) {
		return "بخشی از "+label(kind,num,start,end)
	}
	return fmt.Sprintf("%s %d",labels[kind],num)
}
func openDB(path string) (*sql.DB, error) {
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return nil, e
	}
	db, e := sql.Open("sqlite3", path+"?_journal_mode=WAL&_busy_timeout=5000&_foreign_keys=on&_txlock=immediate")
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	if _, e = db.Exec(schema); e != nil {
		db.Close()
		return nil, e
	}
	if e=initializeDeadlines(db,time.Now().Unix());e!=nil{db.Close();return nil,e}
	return db, nil
}
func current(tx *sql.Tx, g string) (int, error) {
	var c int
	e := tx.QueryRow("SELECT number FROM cycles WHERE group_id=? AND completed IS NULL", g).Scan(&c)
	return c, e
}
func getEntries(tx *sql.Tx, g string, c int, user string) ([]entry, error) {
	q := "SELECT a.id,a.cycle,a.number,a.start,a.end,a.name,a.kind,a.status,COALESCE(d.expires_at,0),COALESCE(d.extended,0) FROM claims a LEFT JOIN claim_deadlines d ON d.claim_id=a.id WHERE a.group_id=? AND a.cycle=? AND a.status!='cancelled'"
	args := []any{g, c}
	if user != "" {
		q += " AND a.user_id=?"
		args = append(args, user)
	}
	q += " ORDER BY a.start"
	rows, e := tx.Query(q, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []entry{}
	for rows.Next() {
		var v entry
		if e = rows.Scan(&v.ID, &v.Cycle, &v.Number, &v.Start, &v.End, &v.Name, &v.Kind, &v.Status,&v.ExpiresAt,&v.Extended); e != nil {
			return nil, e
		}
		v.Label = label(v.Kind, v.Number, v.Start, v.End)
		out = append(out, v)
	}
	return out, rows.Err()
}
func report(tx *sql.Tx, g string, c int) (response, error) {
	r := response{Cycle: c}
	var e error
	r.Entries, e = getEntries(tx, g, c, "")
	if e != nil {
		return r, e
	}
	if e = tx.QueryRow("SELECT count(*) FROM cycles WHERE group_id=? AND completed IS NOT NULL", g).Scan(&r.Completed); e != nil {
		return r, e
	}
	for _, v := range r.Entries {
		if v.Status == "read" {
			r.Read += v.End - v.Start
		} else {
			r.Reserved += v.End - v.Start
		}
	}
	rows, e := tx.Query(`SELECT max(name),sum(kind='juz'),sum(kind='hizb'),sum(kind='page'),sum(end-start) FROM claims WHERE group_id=? AND cycle=? AND status='read' GROUP BY user_id ORDER BY sum(end-start) DESC,user_id`, g, c)
	if e != nil {
		return r, e
	}
	defer rows.Close()
	for rows.Next() {
		var p person
		if e = rows.Scan(&p.Name, &p.Juz, &p.Hizb, &p.Page, &p.Verses); e != nil {
			return r, e
		}
		r.People = append(r.People, p)
	}
	return r, rows.Err()
}
func reportText(r response) string {
	var b strings.Builder
	fmt.Fprintf(&b, "📖 گزارش ختم شماره %d\n\nپیشرفت کل: %.1f درصد\n✅ تلاوت‌شده: %d از %d آیه\n🔖 رزروشده: %d آیه\nآزاد: %d آیه\nختم‌های کامل: %d\n", r.Cycle, float64(r.Read)*100/total, r.Read, total, r.Reserved, total-r.Read-r.Reserved, r.Completed)
	if len(r.People)>0 {
		b.WriteString("\nمشارکت‌کنندگان به ترتیب آیات قرائت‌شده:\n")
		for i,p:=range r.People {
			fmt.Fprintf(&b,"%d. %s — %d آیه\n   %d جزء، %d حزب، %d نوبت صفحه\n",i+1,p.Name,p.Verses,p.Juz,p.Hizb,p.Page)
		}
	} else { b.WriteString("\nهنوز قرائتی ثبت نشده است.") }
	return b.String()
}
func available(k string, entries []entry) []option {
	b := boundaries[k]
	if labels[k] == "" {
		return nil
	}
	var out []option
	for i := 1; i < len(b); i++ {
		a, z := b[i-1], b[i]
		pos := a
		for _, v := range entries {
			if v.End <= pos {
				continue
			}
			if v.Start >= z {
				break
			}
			if v.Start > pos && k == "page" {
				end := min(z, v.Start)
				out = append(out, option{i, pos, end, label(k, i, pos, end)})
				break
			}
			pos = max(pos, v.End)
			if pos >= z {
				break
			}
		}
		if k != "page" {
			free := true
			for _, v := range entries {
				if v.Start < z && v.End > a {
					free = false
					break
				}
			}
			if free {
				out = append(out, option{i, a, z, label(k, i, a, z)})
			}
		} else if pos < z { // first gap only, unless already emitted
			if len(out) == 0 || out[len(out)-1].Number != i {
				out = append(out, option{i, pos, z, label(k, i, pos, z)})
			}
		}
	}
	return out
}
// Corrections only apply to the currently open cycle. An empty user is reserved
// for the authenticated admin handler; bot requests always carry an owner ID.
func readClaim(tx *sql.Tx, group string, cycle, id int, user string) (entry,error) {
 var v entry
 query:="SELECT id,cycle,number,start,end,name,kind,status FROM claims WHERE group_id=? AND cycle=? AND id=? AND status='read'"
 args:=[]any{group,cycle,id}
 if user!=""{query+=" AND user_id=?";args=append(args,user)}
 err:=tx.QueryRow(query,args...).Scan(&v.ID,&v.Cycle,&v.Number,&v.Start,&v.End,&v.Name,&v.Kind,&v.Status)
 return v,err
}
func releaseRead(tx *sql.Tx,group string,v entry) error {
 res,err:=tx.Exec("UPDATE claims SET status='cancelled',read_at=NULL WHERE group_id=? AND cycle=? AND id=? AND status='read'",group,v.Cycle,v.ID)
 if err!=nil{return err};n,err:=res.RowsAffected();if err!=nil{return err};if n!=1{return sql.ErrNoRows};return nil
}
func correctionNotice(v entry) string {
 return fmt.Sprintf("↩️ ثبت تلاوت %s توسط %s اصلاح شد؛ این محدوده دوباره آزاد است.",announcementLabel(v.Kind,v.Number,v.Start,v.End),v.Name)
}
func (s *server) action(q request) (response, error) {
	tx, e := s.db.Begin()
	if e != nil {
		return response{}, e
	}
	defer tx.Rollback()
	r := response{}
	completionNotice := ""
	mut := q.Action == "reserve" || q.Action == "read" || q.Action == "cancel" || q.Action == "undo" || q.Action == "extend"
	if mut && q.Event != "" {
		var cached string
		e = tx.QueryRow("SELECT result FROM events WHERE id=?", q.Group+":"+q.Event).Scan(&cached)
		if e == nil {
			e = json.Unmarshal([]byte(cached), &r)
			return r, e
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return r, e
		}
	}
	c, e := current(tx, q.Group)
	if errors.Is(e, sql.ErrNoRows) {
		return response{Message: "این گروه هنوز فعال نشده است. شناسه گروه: " + q.Group}, nil
	}
	if e != nil {
		return r, e
	}
	r.Cycle = c
	now:=time.Now().Unix()
	if e=sweepDeadlines(tx,now);e!=nil{return r,e}
	switch q.Action {
	case "status":
		r, e = report(tx, q.Group, c)
		if e == nil {
			r.Message = reportText(r)
		}
	case "list", "reserve":
		if labels[q.Kind] == "" {
			r.Message = "نوع قرائت نامعتبر است."
			break
		}
		all, err := getEntries(tx, q.Group, c, "")
		if err != nil {
			return r, err
		}
		opts := available(q.Kind, all)
		if q.Action == "list" {
			r.Options = opts
			r.Message = "بخش آزاد را انتخاب کنید."
			break
		}
		if q.Cycle != c {
			r.Message = "دوره تغییر کرده است؛ فهرست را دوباره باز کنید."
			break
		}
		var limit, active int
		if e = tx.QueryRow("SELECT max_active FROM groups WHERE id=?", q.Group).Scan(&limit); e != nil {
			return r, e
		}
		if e = tx.QueryRow("SELECT count(*) FROM claims WHERE group_id=? AND cycle=? AND user_id=? AND status='reserved'", q.Group, c, q.User).Scan(&active); e != nil {
			return r, e
		}
		if active >= limit {
			r.Message = balebot.Copy("full")
			break
		}
		var found *option
		for _, o := range opts {
			if o.Number == q.Number && o.Start == q.ID {
				found = &o
				break
			}
		}
		if found == nil {
			r.Message = balebot.Copy("busy")
			break
		}
		inserted,err:=tx.Exec("INSERT INTO claims(group_id,cycle,user_id,name,kind,number,start,end,status) VALUES(?,?,?,?,?,?,?,?,'reserved')",q.Group,c,q.User,q.Name,q.Kind,found.Number,found.Start,found.End)
		if err!=nil{return r,err}
		id,err:=inserted.LastInsertId()
		if err!=nil{return r,err}
		hours,err:=deadlineHours(tx,q.Group,q.Kind)
        if err!=nil{return r,err}
        r.ExpiresAt=now+int64(hours)*3600
        if _,err=tx.Exec("INSERT INTO claim_deadlines(claim_id,expires_at,duration_hours) VALUES(?,?,?)",id,r.ExpiresAt,hours);err!=nil{return r,err}
        r.ReaderID=int(id)
		r.ReaderPages=readerPages(found.Start,found.End)
		r.Message = "✅ رزرو شد: " + found.Label + "\nپس از قرائت، از «رزروهای من» پایان را ثبت کنید."
		r.Announcement = fmt.Sprintf("📖 %s، %s را رزرو کرد.", q.Name, announcementLabel(q.Kind,found.Number,found.Start,found.End))
	case "reader":
		var a,z int
		err:=tx.QueryRow("SELECT a.start,a.end,COALESCE(d.expires_at,0),COALESCE(d.extended,0) FROM claims a LEFT JOIN claim_deadlines d ON d.claim_id=a.id WHERE a.id=? AND a.group_id=? AND a.cycle=? AND a.user_id=? AND a.status='reserved'",q.ID,q.Group,c,q.User).Scan(&a,&z,&r.ExpiresAt,&r.Extended)
		if errors.Is(err,sql.ErrNoRows) {r.Message="این رزرو فعال متعلق به شما نیست.";break}
		if err!=nil{return r,err}
		r.ReaderID=q.ID
		r.ReaderPages=readerPages(a,z)
		r.Message="مطالعه رزرو شما"
    case "extend":
        var deadline int64
        var hours int
        var extended bool
        err:=tx.QueryRow("SELECT d.expires_at,d.duration_hours,d.extended FROM claims a JOIN claim_deadlines d ON d.claim_id=a.id WHERE a.id=? AND a.group_id=? AND a.cycle=? AND a.user_id=? AND a.status='reserved'",q.ID,q.Group,c,q.User).Scan(&deadline,&hours,&extended)
        if errors.Is(err,sql.ErrNoRows){r.Message="رزرو فعال پیدا نشد یا مهلت آن تمام شده است.";break}
        if err!=nil{return r,err}
        if extended{r.Message="مهلت این رزرو قبلاً تمدید شده است.";break}
        r.ExpiresAt=deadline+int64(hours)*3600
        r.Extended=true
        if _,err=tx.Exec("UPDATE claim_deadlines SET expires_at=?,extended=1,reminded=0 WHERE claim_id=?",r.ExpiresAt,q.ID);err!=nil{return r,err}
        if _,err=tx.Exec("DELETE FROM outbox WHERE id IN (SELECT id FROM outbox_private WHERE claim_id=?)",q.ID);err!=nil{return r,err}
        r.Message=balebot.Copy("extend")
	case "mine":
		r.Entries, e = getEntries(tx, q.Group, c, q.User)
		r.Message = "قرائت‌های من"
	case "undo_preview","undo":
        if q.User==""{r.Message="درخواست نامعتبر.";break}
        v,err:=readClaim(tx,q.Group,c,q.ID,q.User)
        if errors.Is(err,sql.ErrNoRows){r.Message="تلاوت ثبت‌شده متعلق به شما در ختم جاری یافت نشد. ختم‌های کامل قابل اصلاح نیستند.";break}
        if err!=nil{return r,err}
        if q.Action=="undo_preview"{
            r.UndoID=v.ID
            r.Message="آیا ثبت تلاوت "+label(v.Kind,v.Number,v.Start,v.End)+" را لغو می‌کنید؟ این محدوده برای همه همراهان دوباره آزاد خواهد شد."
            break
        }
        if err=releaseRead(tx,q.Group,v);err!=nil{return r,err}
        r.Message=balebot.Copy("undo")
        r.Announcement=correctionNotice(v)
    case "read", "cancel":
		status := "read"
		if q.Action == "cancel" {
			status = "cancelled"
		}
		var res sql.Result
		res, e = tx.Exec("UPDATE claims SET status=?,read_at=CASE WHEN ?='read' THEN CURRENT_TIMESTAMP ELSE NULL END WHERE id=? AND group_id=? AND cycle=? AND user_id=? AND status='reserved'", status, status, q.ID, q.Group, c, q.User)
		if e != nil {
			return r, e
		}
		n, err := res.RowsAffected()
		if err != nil {
			return r, err
		}
		if n == 0 {
			r.Message = "رزرو فعال متعلق به شما یافت نشد."
			break
		}
		var kind string
		var number,start,end int
		if err := tx.QueryRow("SELECT kind,number,start,end FROM claims WHERE id=? AND group_id=? AND cycle=? AND user_id=?",q.ID,q.Group,c,q.User).Scan(&kind,&number,&start,&end);err!=nil { return r,err }
		if status == "cancelled" {
			r.Announcement = fmt.Sprintf("↩️ %s، رزرو %s را آزاد کرد.", q.Name, announcementLabel(kind,number,start,end))
			r.Message = balebot.Copy("cancel")
			break
		}
		r.Message = balebot.Copy("read")
		r.Announcement = fmt.Sprintf("✅ %s، %s را تلاوت کرد. قبول باشد.",q.Name,announcementLabel(kind,number,start,end))
		summary, err := report(tx, q.Group, c)
		if err != nil {
			return r, err
		}
		if summary.Read == total {
			if _, e = tx.Exec("UPDATE cycles SET completed=CURRENT_TIMESTAMP WHERE group_id=? AND number=?", q.Group, c); e != nil {
				return r, e
			}
			summary.Completed++
			if _, e = tx.Exec("INSERT INTO cycles(group_id,number) VALUES(?,?)", q.Group, c+1); e != nil {
				return r, e
			}
			completionNotice = fmt.Sprintf("🌿 ختم شماره %d کامل شد!\n%s\nختم شماره %d آغاز شد.",c,balebot.Copy("complete"),c+1)
			r.Message += "\nختم کامل شد؛ دور بعدی آغاز شد."
		} else {r.UndoID=q.ID}
	default:
		r.Message = "درخواست نامعتبر."
	}
	if e != nil {
		return r, e
	}
	if r.Announcement!="" {
		var reserve,read,cancel bool
		if e=tx.QueryRow("SELECT COALESCE(s.notify_reserve,0),COALESCE(s.notify_read,0),COALESCE(s.notify_cancel,0) FROM groups g LEFT JOIN group_bot_state s ON s.group_id=g.id WHERE g.id=?",q.Group).Scan(&reserve,&read,&cancel);e!=nil{return r,e}
		if (q.Action=="reserve"&&reserve)||(q.Action=="read"&&read)||(q.Action=="cancel"&&cancel)||(q.Action=="undo"&&(read||cancel)) {
			if _,e=tx.Exec("INSERT INTO outbox(group_id,message) VALUES(?,?)",q.Group,r.Announcement);e!=nil{return r,e}
		}
	}
	if completionNotice!="" {
		if _,e=tx.Exec("INSERT INTO outbox(group_id,message) VALUES(?,?)",q.Group,completionNotice);e!=nil{return r,e}
	}
	if mut && q.Event != "" {
		raw, err := json.Marshal(r)
		if err != nil {
			return r, err
		}
		if _, e = tx.Exec("INSERT INTO events(id,result) VALUES(?,?)", q.Group+":"+q.Event, string(raw)); e != nil {
			return r, e
		}
	}
	return r, tx.Commit()
}
func jsonOut(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(v)
}
func (s *server) authorized(w http.ResponseWriter, r *http.Request) bool {
	if !equal(r.Header.Get("Authorization"), "Bearer "+s.botKey) {
		http.Error(w, "Unauthorized", 401)
		return false
	}
	return true
}
func (s *server) api(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(w, r) {
		return
	}
	var q request
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&q) != nil || q.Group == "" || q.User == "" || len(q.Group) > 64 || len(q.User) > 64 || len(q.Name) > 200 || len(q.Event) > 100 {
		http.Error(w, "Bad request", 400)
		return
	}
	out, e := s.action(q)
	if e != nil {
		log.Print("action: ", e)
		http.Error(w, "Database error", 500)
		return
	}
	jsonOut(w, out)
}
func (s *server) outbox(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(w, r) {
		return
	}
	type msg struct {
		ID             int
		Group, Message, DeleteMessageID, PrivateUser string
	}
	rows, e := s.db.Query("SELECT o.id,o.group_id,o.message,COALESCE(d.message_id,''),COALESCE(p.user_id,'') FROM outbox o LEFT JOIN outbox_delete d ON d.id=o.id LEFT JOIN outbox_private p ON p.id=o.id LEFT JOIN claims a ON a.id=p.claim_id LEFT JOIN claim_deadlines cd ON cd.claim_id=a.id WHERE p.id IS NULL OR (a.status='reserved' AND p.expires_at=cd.expires_at AND p.expires_at>?) ORDER BY p.id IS NOT NULL,o.id LIMIT 20",time.Now().Unix())
	if e != nil {
		http.Error(w, "Database error", 500)
		return
	}
	defer rows.Close()
	out := []msg{}
	for rows.Next() {
		var m msg
		if e = rows.Scan(&m.ID, &m.Group, &m.Message, &m.DeleteMessageID,&m.PrivateUser); e != nil {
			http.Error(w, "Database error", 500)
			return
		}
		out = append(out, m)
	}
	if rows.Err() != nil {
		http.Error(w, "Database error", 500)
		return
	}
	jsonOut(w, out)
}
func (s *server) ack(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(w, r) {
		return
	}
	var q struct{ ID int }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&q) != nil || q.ID <= 0 {
		http.Error(w, "Bad request", 400)
		return
	}
	if _, e := s.db.Exec("DELETE FROM outbox WHERE id=?", q.ID); e != nil {
		http.Error(w, "Database error", 500)
		return
	}
	w.WriteHeader(204)
}
func (s *server) groups() ([]group, error) {
	rows, e := s.db.Query("SELECT g.id,g.title,g.max_active,g.daily,COALESCE(s.notify_reserve,0),COALESCE(s.notify_read,0),COALESCE(s.notify_cancel,0),COALESCE(s.message_id,''),COALESCE(s.pinned,0),COALESCE(d.juz_hours,168),COALESCE(d.hizb_hours,72),COALESCE(d.page_hours,24) FROM groups g LEFT JOIN group_bot_state s ON s.group_id=g.id LEFT JOIN group_deadlines d ON d.group_id=g.id ORDER BY g.title")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []group{}
	for rows.Next() {
		var g group
		if e = rows.Scan(&g.ID, &g.Title, &g.Limit, &g.Daily,&g.NotifyReserve,&g.NotifyRead,&g.NotifyCancel,&g.DashboardID,&g.DashboardPinned,&g.JuzHours,&g.HizbHours,&g.PageHours); e != nil {
			return nil, e
		}
		out = append(out, g)
	}
	return out, rows.Err()
}
// Delete only the selected group's data in one transaction. Keep durable cleanup jobs
// for bot-authored dashboard messages, independent of the group's lifetime.
func deleteGroup(tx *sql.Tx,id string) error {
 var found string
 if err:=tx.QueryRow("SELECT id FROM groups WHERE id=?",id).Scan(&found);err!=nil{return err}
 var current,old string
 if err:=tx.QueryRow("SELECT COALESCE(s.message_id,''),COALESCE(m.old_message_id,'') FROM groups g LEFT JOIN group_bot_state s ON s.group_id=g.id LEFT JOIN group_dashboard_media m ON m.group_id=g.id WHERE g.id=?",id).Scan(&current,&old);err!=nil{return err}
 for _,stmt:=range []string{
  "DELETE FROM outbox WHERE group_id=? AND id NOT IN (SELECT id FROM outbox_delete)",
  "DELETE FROM events WHERE substr(id,1,length(?)+1)=?||':'",
  "DELETE FROM claims WHERE group_id=?",
  "DELETE FROM cycles WHERE group_id=?",
  "DELETE FROM group_dashboard_media WHERE group_id=?",
  "DELETE FROM group_bot_state WHERE group_id=?",
  "DELETE FROM groups WHERE id=?",
 } {
  args:=[]any{id}
  if strings.HasPrefix(stmt,"DELETE FROM events"){args=append(args,id)}
  if _,err:=tx.Exec(stmt,args...);err!=nil{return err}
 }
 return queueDashboardCleanup(tx,id,current,old)
}
func queueDashboardCleanup(tx *sql.Tx,id string,mids ...string) error {
 for _,mid:=range mids {
  n,err:=strconv.ParseInt(mid,10,64)
  if err!=nil||n<=0{continue}
  var count int
  if err=tx.QueryRow("SELECT count(*) FROM outbox o JOIN outbox_delete d ON d.id=o.id WHERE o.group_id=? AND d.message_id=?",id,mid).Scan(&count);err!=nil{return err}
  if count>0{continue}
  res,err:=tx.Exec("INSERT INTO outbox(group_id,message) VALUES(?,'')",id)
  if err!=nil{return err}
  job,err:=res.LastInsertId();if err!=nil{return err}
  if _,err=tx.Exec("INSERT INTO outbox_delete(id,message_id) VALUES(?,?)",job,mid);err!=nil{return err}
 }
 return nil
}
func (s *server) admin(w http.ResponseWriter, r *http.Request) {
	u, p, ok := r.BasicAuth()
	if !ok || !equal(u, "admin") || !equal(p, s.adminPassword) {
		w.Header().Set("WWW-Authenticate", `Basic realm="Hamtalavat", charset="UTF-8"`)
		http.Error(w, "Unauthorized", 401)
		return
	}
	csrf := fmt.Sprintf("%x", sha256.Sum256([]byte("csrf:"+s.botKey+":"+s.adminPassword)))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	if r.Method == "POST" {
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" || r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "https://"+r.Host && r.Header.Get("Origin") != "http://"+r.Host {
			http.Error(w, "Forbidden", 403)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
		if r.ParseForm() != nil {
			http.Error(w, "Bad form", 400)
			return
		}
		if !equal(r.Form.Get("csrf"), csrf) {
			http.Error(w, "Forbidden", 403)
			return
		}
		if r.Form.Get("action")=="copy" {s.saveCopy(w,r);return}
		id := r.Form.Get("group")
		if _, e := strconv.ParseInt(id, 10, 64); e != nil {
			http.Error(w, "Invalid chat ID", 400)
			return
		}
		tx, e := s.db.Begin()
		if e != nil {
			http.Error(w, "Database error", 500)
			return
		}
		defer tx.Rollback()
		switch r.Form.Get("action") {
		case "group":
			title := strings.TrimSpace(r.Form.Get("title"))
			limit, _ := strconv.Atoi(r.Form.Get("limit"))
			if title == "" || len(title) > 200 || limit < 1 || limit > 100 {
				http.Error(w, "Invalid settings", 400)
				return
			}
			_, e = tx.Exec("INSERT INTO groups(id,title,max_active,daily) VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET title=excluded.title,max_active=excluded.max_active,daily=excluded.daily", id, title, limit, r.Form.Get("daily") == "on")
			if e == nil {
				_, e = tx.Exec("INSERT OR IGNORE INTO cycles(group_id,number) VALUES(?,1)", id)
			}
			if e==nil {
				_,e=tx.Exec("INSERT INTO group_bot_state(group_id,notify_reserve,notify_read,notify_cancel) VALUES(?,?,?,?) ON CONFLICT(group_id) DO UPDATE SET notify_reserve=excluded.notify_reserve,notify_read=excluded.notify_read,notify_cancel=excluded.notify_cancel",id,r.Form.Get("notify_reserve")=="on",r.Form.Get("notify_read")=="on",r.Form.Get("notify_cancel")=="on")
			}
		case "deadlines":
			j,je:=strconv.Atoi(r.Form.Get("juz_hours"));h,he:=strconv.Atoi(r.Form.Get("hizb_hours"));p,pe:=strconv.Atoi(r.Form.Get("page_hours"))
			if je!=nil||he!=nil||pe!=nil||j<1||j>720||h<1||h>720||p<1||p>720{http.Error(w,"Invalid deadlines",400);return}
			_,e=tx.Exec("INSERT INTO group_deadlines(group_id,juz_hours,hizb_hours,page_hours) VALUES(?,?,?,?) ON CONFLICT(group_id) DO UPDATE SET juz_hours=excluded.juz_hours,hizb_hours=excluded.hizb_hours,page_hours=excluded.page_hours",id,j,h,p)
		case "report":
			// Refresh the existing dashboard instead of posting another report.
			_,e=tx.Exec("INSERT INTO group_bot_state(group_id) VALUES(?) ON CONFLICT(group_id) DO UPDATE SET pinned=0",id)
		case "reset_dashboard":
			// Only use if the previous dashboard was manually deleted.
			_,e=tx.Exec("UPDATE group_bot_state SET message_id='',digest='',pinned=0 WHERE group_id=?",id)
			if e==nil {_,e=tx.Exec("DELETE FROM group_dashboard_media WHERE group_id=?",id)}
		case "delete_group":
			if r.Form.Get("confirm_group") != id {
				http.Error(w, "شناسه تأیید با شناسه گروه یکسان نیست.", 400)
				return
			}
			e = deleteGroup(tx,id)
			if errors.Is(e,sql.ErrNoRows) {http.Error(w,"گروه یافت نشد.",404);return}
        case "undo_read":
            claim,err:=strconv.Atoi(r.Form.Get("claim"))
            if err!=nil||claim<=0||r.Form.Get("confirm")!="yes"{http.Error(w,"Invalid correction",400);return}
            c,err:=current(tx,id)
            if errors.Is(err,sql.ErrNoRows){http.Error(w,"ختم جاری یافت نشد.",404);return}
            if err!=nil{e=err;break}
            v,err:=readClaim(tx,id,c,claim,"")
            if errors.Is(err,sql.ErrNoRows){http.Error(w,"تلاوت در ختم جاری یافت نشد.",409);return}
            if err!=nil{e=err;break}
            e=releaseRead(tx,id,v)
            if e==nil{
                var notify bool
                e=tx.QueryRow("SELECT COALESCE(s.notify_read,0) OR COALESCE(s.notify_cancel,0) FROM groups g LEFT JOIN group_bot_state s ON s.group_id=g.id WHERE g.id=?",id).Scan(&notify)
                if e==nil&&notify{_,e=tx.Exec("INSERT INTO outbox(group_id,message) VALUES(?,?)",id,correctionNotice(v))}
            }
		case "cancel":
			var claim int
			claim, e = strconv.Atoi(r.Form.Get("claim"))
			if e == nil {
				_, e = tx.Exec("UPDATE claims SET status='cancelled' WHERE group_id=? AND id=? AND status='reserved'", id, claim)
			}
		default:
			http.Error(w, "Bad action", 400)
			return
		}
		if e != nil {
			log.Print(e)
			http.Error(w, "Database error", 500)
			return
		}
		if tx.Commit() != nil {
			http.Error(w, "Database error", 500)
			return
		}
		if r.Form.Get("action")=="delete_group" {http.Redirect(w,r,"/?deleted=1",303);return}
		http.Redirect(w, r, "/?group="+id, 303)
		return
	}
	groups, e := s.groups()
	if e != nil {
		http.Error(w, "Database error", 500)
		return
	}
	d := pageData{TextFields:append([]balebot.Field(nil),balebot.Fields...),Saved:r.URL.Query().Get("saved")=="1",Groups: groups, CSRF: csrf, Deleted: r.URL.Query().Get("deleted")=="1"}
	for i,f:=range d.TextFields {d.TextFields[i].Default=balebot.Copy(f.Key)}
	id := r.URL.Query().Get("group")
	if id == "" && len(groups) > 0 {
		id = groups[0].ID
	}
	for _, g := range groups {
		if g.ID == id {
			d.Group = g
            d.PublicLink=balebot.PublicURL(s.botKey,g.ID)
			break
		}
	}
	if d.Group.ID != "" {
		tx, e := s.db.Begin()
		if e != nil {
			http.Error(w, "Database error", 500)
			return
		}
		defer tx.Rollback()
		c, e := current(tx, id)
		if e == nil {
			d.Report, e = report(tx, id, c)
		}
		if e == nil {
			rows, err := tx.Query("SELECT number FROM cycles WHERE group_id=? AND completed IS NOT NULL ORDER BY number DESC LIMIT 50", id)
			if err != nil {
				e = err
			} else {
				var nums []int
				for rows.Next() {
					var n int
					if err = rows.Scan(&n); err != nil {
						break
					}
					nums = append(nums, n)
				}
				if err == nil {
					err = rows.Err()
				}
				rows.Close()
				if err != nil {
					e = err
				} else {
					for _, n := range nums {
						var h response
						h, e = report(tx, id, n)
						if e != nil {
							break
						}
						d.History = append(d.History, h)
					}
				}
			}
		}
		if e != nil {
			http.Error(w, "Database error", 500)
			return
		}
		tx.Commit()
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if e = s.ui.Execute(w, d); e != nil {
		log.Print(e)
	}
}
func main() {
	key, pwd := os.Getenv("BOT_API_KEY"), os.Getenv("ADMIN_PASSWORD")
	if len(key) < 24 || len(pwd) < 12 {
		log.Fatal("Configure BOT_API_KEY (24+ chars) and ADMIN_PASSWORD (12+ chars)")
	}
	db, e := openDB(env("DB_PATH", "/data/hamayeh.db"))
	if e != nil {
		log.Fatal(e)
	}
	defer db.Close()
	ui := template.Must(template.New("admin").Funcs(template.FuncMap{"pct": func(n int) string { return fmt.Sprintf("%.1f", float64(n)*100/total) }, "label": label, "free": func(a, b int) int { return total - a - b }}).Parse(adminHTML))
	s := &server{db, key, pwd, ui}
    if err:=s.loadCopy();err!=nil{log.Fatal(err)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if db.PingContext(r.Context()) != nil {
			http.Error(w, "unhealthy", 503)
			return
		}
		fmt.Fprint(w, "ok")
	})
	mux.HandleFunc("POST /api/action", s.api)
	mux.HandleFunc("GET /api/outbox", s.outbox)
	mux.HandleFunc("GET /read",readerWeb)
	mux.HandleFunc("GET /api/groups", s.botGroups)
	mux.HandleFunc("GET /api/dashboards", s.botDashboards)
	mux.HandleFunc("POST /api/dashboard", s.saveDashboard)
	mux.HandleFunc("POST /api/ack", s.ack)
	mux.HandleFunc("GET /admin-header.jpg",func(w http.ResponseWriter,r *http.Request){
  w.Header().Set("Content-Type","image/jpeg")
  w.Header().Set("Cache-Control","public, max-age=86400")
  _,_=w.Write(adminHeaderJPEG)
 })
 mux.HandleFunc("GET /k/{key}", s.publicKhatm)
 mux.HandleFunc("GET /{$}", s.admin)
	mux.HandleFunc("POST /{$}", s.admin)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	go s.deadlineLoop(ctx)
	h := &http.Server{Addr: ":" + env("PORT", "8080"), Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		h.Shutdown(c)
	}()
	if token := strings.TrimSpace(os.Getenv("BALE_TOKEN")); token != "" {
		go balebot.Run(ctx, token, "http://127.0.0.1:"+env("PORT", "8080"), key)
	} else {
		log.Print("Bale bot disabled: BALE_TOKEN not configured")
	}
	log.Print("Listening on ", h.Addr)
	if e = h.ListenAndServe(); e != nil && !errors.Is(e, http.ErrServerClosed) {
		log.Fatal(e)
	}
}
