package balebot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGroupIDWithoutBackend(t *testing.T) {
	for _, cmd := range []string{"/id", "/id@hamtalavat_bot"} {
		t.Run(cmd, func(t *testing.T) {
			var got map[string]any
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/sendMessage" {
					t.Errorf("unexpected API method: %s", r.URL.Path)
				}
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Error(err)
				}
				w.Write([]byte(`{"ok":true}`))
			}))
			defer api.Close()
			b := &Bot{base: api.URL, api: "http://127.0.0.1:1", client: api.Client()}
			err := b.handle(context.Background(), Update{Message: &Message{Chat: Chat{ID: "-123456789", Type: "group"}, From: User{ID: "123"}, Text: cmd}})
			if err != nil {
				t.Fatal(err)
			}
			if got["chat_id"] != "-123456789" || !strings.Contains(got["text"].(string), "-123456789") {
				t.Fatalf("unexpected message: %#v", got)
			}
		})
	}
}

func TestWelcomeWithPicture(t *testing.T) {
	for _,failPhoto := range []bool{false,true} {
		t.Run(fmtBool(failPhoto),func(t *testing.T){
			var caption,markup string
			var photo, fallback bool
			api:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				switch r.URL.Path {
				case "/api/action":
					w.Write([]byte(`{"Cycle":1,"Read":100,"Reserved":20,"Message":"report"}`))
				case "/sendPhoto":
					if err:=r.ParseMultipartForm(1<<20);err!=nil {t.Error(err);http.Error(w,"invalid",400);return}
					caption=r.FormValue("caption")
					markup=r.FormValue("reply_markup")
					file,_,err:=r.FormFile("photo")
					if err!=nil {t.Error(err);http.Error(w,"missing photo",400);return}
					file.Close()
					photo=true
					if failPhoto {http.Error(w,"simulated error",500);return}
					w.Write([]byte(`{"ok":true}`))
				case "/sendMessage":
					var data struct {Text string; ReplyMarkup json.RawMessage `json:"reply_markup"`}
					if err:=json.NewDecoder(r.Body).Decode(&data);err!=nil {t.Error(err)}
					caption=data.Text
					markup=string(data.ReplyMarkup)
					fallback=true
					w.Write([]byte(`{"ok":true}`))
				default:
					t.Errorf("unexpected path: %s",r.URL.Path)
					http.Error(w,"not found",404)
				}
			}))
			defer api.Close()
			b:= &Bot{base:api.URL,api:api.URL,client:api.Client()}
			if err:=b.handle(context.Background(),Update{Message:&Message{Chat:Chat{ID:"4837174442",Type:"group"},From:User{ID:"123"},Text:"/start"}});err!=nil{t.Fatal(err)}
			if !photo || fallback!=failPhoto || !strings.Contains(caption,"هم‌تلاوت") || strings.Contains(caption,"4837174442") || !strings.Contains(markup,"list:juz:0") {
				t.Fatalf("bad response: photo=%t fallback=%t caption=%q markup=%q",photo,fallback,caption,markup)
			}
		})
	}
}

func fmtBool(v bool) string { if v {return "fallback"};return "photo" }

func TestSelectionPreview(t *testing.T) {
	r:=Response{Cycle:2,Options:[]Option{{Number:14,Start:1,End:4,Label:"جزء 14 (حجر، آیه 1 تا نحل، آیه 128)"}}}
	text,buttons:=options(r,"juz",0)
	if !strings.Contains(text,"حجر") || buttons[0][0].Data!="preview:juz:2:14:1" {t.Fatalf("bad options: %s %#v",text,buttons)}
	text,buttons=preview(r,Request{Kind:"juz",Number:14,Cycle:2,ID:1})
	if !strings.Contains(text,"تعداد آیات: ۳") || buttons[0][0].Data!="reserve:juz:2:14:1" { t.Fatalf("bad preview: %s %#v",text,buttons) }
	_,buttons=preview(r,Request{Kind:"juz",Number:14,Cycle:1,ID:1})
	if strings.HasPrefix(buttons[0][0].Data,"reserve:") {t.Fatal("stale cycle can be confirmed")}
}

func TestOccasionCalendar(t *testing.T) {
	d:=time.Date(2026,12,23,12,0,0,0,time.UTC)
	y,m,day:=hijriDate(d,0)
	if y!=1448 || m!=7 || day!=13 { t.Fatalf("hijri date: %d-%d-%d",y,m,day) }
	if got:=occasionForDate(d,0);got.art!="celebration" || !strings.Contains(got.message,"علی") { t.Fatalf("incorrect occasion: %+v",got) }
	if got:=occasionForDate(d,2);got.art!="mourning" {t.Fatalf("offset not applied: %+v",got)}
	for _,name:=range []string{"welcome","celebration","mourning","ramadan"} {
		b,err:=artFS.ReadFile("art/"+name+".jpg")
		if err!=nil || len(b)<2 || b[0]!=0xff || b[1]!=0xd8 {t.Fatalf("invalid art: %s, %v",name,err)}
	}
}
