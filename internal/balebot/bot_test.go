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
				case "/api/groups":
					w.Write([]byte(`[{"ID":"4837174442","Title":"هم‌تلاوت"}]`))
				case "/getChatMember":
					w.Write([]byte(`{"ok":true,"result":{"status":"member"}}`))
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
			if err:=b.handle(context.Background(),Update{Message:&Message{Chat:Chat{ID:"123",Type:"private"},From:User{ID:"123"},Text:"/start"}});err!=nil{t.Fatal(err)}
			if !photo || fallback!=failPhoto || !strings.Contains(caption,"هم‌تلاوت") || strings.Contains(caption,"4837174442") || !strings.Contains(markup,"g:4837174442:list:juz:0") {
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
	for _,name:=range []string{"welcome","celebration","mourning","ramadan","heritage"} {
		b,err:=artFS.ReadFile("art/"+name+".jpg")
		if err!=nil || len(b)<2 || b[0]!=0xff || b[1]!=0xd8 {t.Fatalf("invalid art: %s, %v",name,err)}
	}
}

func TestExtendedCalendarCoverage(t *testing.T) {
	if len(historicalOccasions)<150 { t.Fatal("extended calendar incomplete") }
	for key, o := range historicalOccasions {
		if key[0]<1 || key[0]>12 || key[1]<1 || key[1]>30 || o.message=="" { t.Fatalf("invalid date: %v", key) }
		if _,err:=artFS.ReadFile("art/"+o.art+".jpg");err!=nil {t.Fatal(err)}
	}
	start:=time.Date(2026,1,1,12,0,0,0,time.UTC)
	for i:=0;i<366;i++ {
		o:=occasionForDate(start.AddDate(0,0,i),0)
		if o.message=="" {t.Fatal("empty daily message")}
		if _,err:=artFS.ReadFile("art/"+o.art+".jpg");err!=nil {t.Fatal(err)}
	}
	if got:=dailyReflection(4,2);got.art!="welcome" || !strings.Contains(got.message,"پیشنهاد تلاوت امروز") {t.Fatalf("invalid fallback: %+v",got)}
}


func TestPrivateReserveAndGroupSilence(t *testing.T) {
	var sent struct { ChatID string `json:"chat_id"`;Text string; ReplyMarkup json.RawMessage `json:"reply_markup"` }
	actions,sends:=0,0
	member:=true
	api:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		switch r.URL.Path {
		case "/answerCallbackQuery": w.Write([]byte(`{"ok":true}`))
		case "/api/groups":w.Write([]byte(`[{"ID":"456","Title":"group"}]`))
		case "/getChatMember":
			if member {w.Write([]byte(`{"ok":true,"result":{"status":"member"}}`))}else{w.Write([]byte(`{"ok":true,"result":{"status":"left"}}`))}
		case "/api/action":
			actions++
			var q Request
			if err:=json.NewDecoder(r.Body).Decode(&q);err!=nil || q.Group!="456" || q.User!="12" || q.Action!="reserve" {t.Errorf("bad action: %+v %v",q,err)}
			w.Write([]byte(`{"Cycle":1,"Message":"✅ رزرو شد: صفحه 274","Announcement":"مهدی، صفحه 274 را رزرو کرد."}`))
		case "/sendMessage":
			sends++
			if err:=json.NewDecoder(r.Body).Decode(&sent);err!=nil {t.Error(err)}
			w.Write([]byte(`{"ok":true}`))
		default: t.Errorf("unexpected path %s",r.URL.Path); http.Error(w,"not found",404)
		}
	}))
	defer api.Close()
	b:= &Bot{base:api.URL,api:api.URL,client:api.Client()}
	u:=Update{ID:1,Callback:&Callback{ID:"click",From:User{ID:"12"},Message:Message{Chat:Chat{ID:"456",Type:"group"}},Data:"reserve:page:1:274:1"}}
	if err:=b.handle(context.Background(),u);err!=nil {t.Fatal(err)}
	if actions!=0||sends!=0{t.Fatal("old group menu created messages or mutated data")}
	u.Callback.Message.Chat=Chat{ID:"12",Type:"private"}
	u.Callback.Data="g:456:reserve:page:1:274:1"
	if err:=b.handle(context.Background(),u);err!=nil{t.Fatal(err)}
	if actions!=1||sends!=1||sent.ChatID!="12"||!strings.Contains(sent.Text,"۲۷۴")||!strings.Contains(string(sent.ReplyMarkup),"g:456:mine"){t.Fatalf("bad private result: %+v",sent)}
	member=false
	if err:=b.handle(context.Background(),u);err!=nil{t.Fatal(err)}
	if actions!=1||!strings.Contains(sent.Text,"تأیید نشد"){t.Fatal("nonmember allowed")}
}

func TestDashboardSingleMessage(t *testing.T) {
 var stored dashboardState
 creates,edits,pins,deletes:=0,0,0,0
 api:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  switch r.URL.Path {
  case "/sendPhoto":
   creates++;if err:=r.ParseMultipartForm(2<<20);err!=nil{t.Error(err)}
   if creates==1{w.Write([]byte(`{"ok":true,"result":{"message_id":83}}`))}else{w.Write([]byte(`{"ok":true,"result":{"message_id":84}}`))}
  case "/editMessageCaption": edits++;w.Write([]byte(`{"ok":true}`))
  case "/pinChatMessage": pins++;w.Write([]byte(`{"ok":true}`))
  case "/deleteMessage": deletes++;w.Write([]byte(`{"ok":true}`))
  case "/api/dashboard":
   if err:=json.NewDecoder(r.Body).Decode(&stored);err!=nil{t.Error(err)}
   w.WriteHeader(204)
  default:t.Errorf("unexpected path %s",r.URL.Path);http.Error(w,"bad",400)
  }
 }))
 defer api.Close()
 b:=&Bot{base:api.URL,api:api.URL,client:api.Client()}
 d:=dashboardState{Group:"456",Title:"ختم",Cycle:1,MessageID:"82",Pinned:true}
 now:=time.Date(2026,12,23,9,0,0,0,time.FixedZone("Tehran",12600))
 if err:=b.syncDashboardAt(context.Background(),d,now);err!=nil{t.Fatal(err)}
 if stored.MessageID!="83"||!stored.Pinned||stored.ArtKey!="devotional_circle"||stored.OldMessageID!=""||creates!=1||pins!=1||deletes!=1{t.Fatalf("bad migration %+v",stored)}
 d=stored
 if err:=b.syncDashboardAt(context.Background(),d,now);err!=nil{t.Fatal(err)}
 if creates!=1||edits!=0||pins!=1{t.Fatal("unchanged status recreated")}
 d.Read=7
 if err:=b.syncDashboardAt(context.Background(),d,now);err!=nil{t.Fatal(err)}
 if creates!=1||edits!=1||pins!=1{t.Fatal("changed status not edited")}
 d=stored
 if err:=b.syncDashboardAt(context.Background(),d,now.Add(5*time.Hour));err!=nil{t.Fatal(err)}
 if creates!=2||pins!=2||deletes!=2||stored.MessageID!="84"||stored.ArtKey!=dashboardArt(d,now.Add(5*time.Hour))||stored.OldMessageID!=""{t.Fatalf("bad rotation %+v",stored)}
}

func TestOutboxDashboardDeletion(t *testing.T) {
 deleted,acked:=0,0
 api:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  switch r.URL.Path {
  case "/api/outbox":w.Write([]byte(`[{"ID":9,"Group":"456","Message":"","DeleteMessageID":"83"}]`))
  case "/deleteMessage":
   var q map[string]any
   if err:=json.NewDecoder(r.Body).Decode(&q);err!=nil{t.Error(err)}
   if q["chat_id"]!="456"||q["message_id"]!=float64(83){t.Errorf("bad delete %+v",q)}
   deleted++;w.Write([]byte(`{"ok":true}`))
  case "/api/ack":acked++;w.WriteHeader(204)
  default:t.Errorf("unexpected request %s",r.URL.Path);w.WriteHeader(400)
  }
 }))
 defer api.Close()
 b:=&Bot{base:api.URL,api:api.URL,client:api.Client()}
 b.outbox(context.Background())
 if deleted!=1||acked!=1{t.Fatalf("deleted=%d acked=%d",deleted,acked)}
}

func TestUndoOptionsPagination(t *testing.T){
 r:=Response{Cycle:1}
 for i:=1;i<=10;i++{r.Entries=append(r.Entries,Entry{ID:i,Label:"صفحه",Status:"read"})}
 r.Entries=append(r.Entries,Entry{ID:99,Status:"reserved"})
 _,buttons:=undoOptions(r,8)
 if len(buttons)!=4||buttons[0][0].Data!="undo_preview:9"||buttons[1][0].Data!="undo_preview:10"||buttons[2][0].Data!="undo_list:0"{t.Fatalf("bad correction list %+v",buttons)}
}

func TestNoGroupSelector(t *testing.T) {
 buttons:=scopeButtons("42",menu())
 for _,row:=range buttons{for _,v:=range row{if strings.Contains(v.Data,"groups"){t.Fatal("group selector exposed")}}}
}
func TestDevotionalAssets(t *testing.T){
 for _,name:=range []string{"circle","lantern","najaf","karbala","mashhad","kazimayn","samarra","baqi"}{
  if _,err:=artFS.ReadFile("art/devotional_"+name+".jpg");err!=nil{t.Fatal(err)}
 }
}

func TestDashboardTextProgress(t *testing.T) {
 text:=dashboardText(dashboardState{Cycle:1,Read:549},time.Now())
 for _,part:=range []string{"۸.۸٪ تلاوت شده","۵۴۹ آیه تلاوت‌شده","۰ آیه رزروشده","۵۶۸۷ آیه باقی‌مانده"} {
  if !strings.Contains(text,part){t.Fatalf("missing %q in %q",part,text)}
 }
 if strings.ContainsAny(text,"🟩⬜"){t.Fatal("obsolete progress blocks still present")}
}
