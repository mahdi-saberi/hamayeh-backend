package balebot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type ID string

func (i *ID) UnmarshalJSON(b []byte) error {
	var s string
	if len(b) > 0 && b[0] == '"' {
		if e := json.Unmarshal(b, &s); e != nil {
			return e
		}
	} else {
		s = string(b)
	}
	if _, e := strconv.ParseInt(s, 10, 64); e != nil {
		return e
	}
	*i = ID(s)
	return nil
}

type User struct {
	ID    ID
	First string `json:"first_name"`
	Last  string `json:"last_name"`
}
type Chat struct {
	ID   ID
	Type string
}
type Message struct {
	MessageID ID `json:"message_id"`
	Chat Chat
	From User
	Text string
}
type Callback struct {
	ID      string
	From    User
	Message Message
	Data    string
}
type Update struct {
	ID       int64 `json:"update_id"`
	Message  *Message
	Callback *Callback `json:"callback_query"`
}
type Request struct {
	Action, Group, User, Name, Kind, Event string
	Number, Cycle, ID                      int
}
type Option struct {
	Number, Start, End int
	Label              string
}
type Entry struct {
	ID, Cycle, Number, Start, End int
	Name, Kind, Status, Label     string
	ExpiresAt int64
	Extended bool
}
type Response struct {
	Announcement string
	Message string
	Cycle   int
	Read, Reserved, Completed int
	Options []Option
	Entries []Entry
	UndoID int
	ExpiresAt int64
	Extended bool
	ReaderID int
	ReaderPages []readerPage
}
type Outbox struct {
	ID             int
	Group, Message, DeleteMessageID, PrivateUser string
}
type Button struct {
	Text string `json:"text"`
	Data string `json:"callback_data"`
}
type Bot struct {
	base, api, key string
	client         *http.Client
	flowMu sync.Mutex
	flows map[string]privateMessages
}

var labels = map[string]string{"juz": "جزء", "hizb": "حزب", "page": "صفحه"}

func env(k, d string) string {
	if x := os.Getenv(k); x != "" {
		return x
	}
	return d
}
func (b *Bot) call(ctx context.Context, method string, body any, result any) error {
	raw, e := json.Marshal(body)
	if e != nil {
		return e
	}
	r, e := http.NewRequestWithContext(ctx, "POST", b.base+"/"+method, bytes.NewReader(raw))
	if e != nil {
		return errors.New("invalid Bale request")
	}
	r.Header.Set("Content-Type", "application/json")
	res, e := b.client.Do(r)
	if e != nil {
		return errors.New("Bale connection failed")
	}
	defer res.Body.Close()
	var v struct {
		OK          bool
		Result      json.RawMessage
		Description string
	}
	if e = json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&v); e != nil {
		if res.StatusCode!=200 { return fmt.Errorf("Bale %s HTTP %d",method,res.StatusCode) }
		return e
	}
	if (method=="editMessageText"||method=="editMessageCaption"||method=="editMessageMedia") && strings.Contains(strings.ToLower(v.Description),"not modified") {return nil}
	if method=="deleteMessage" && (strings.Contains(strings.ToLower(v.Description),"message to delete not found") || strings.Contains(strings.ToLower(v.Description),"message not found")) {return nil}
	if res.StatusCode!=200 {return fmt.Errorf("Bale %s HTTP %d",method,res.StatusCode)}
	if !v.OK {return fmt.Errorf("Bale %s rejected request",method)}
	if method=="sendMessage"||method=="sendPhoto"||method=="sendAudio" {
		var m struct{MessageID ID `json:"message_id"`}
		_ = json.Unmarshal(v.Result,&m)
		notePrivateSend(ctx,m.MessageID)
	}
	if result != nil {
		return json.Unmarshal(v.Result, result)
	}
	return nil
}
func (b *Bot) backend(ctx context.Context, method, path string, body, result any) error {
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	r, e := http.NewRequestWithContext(ctx, method, b.api+path, bytes.NewReader(raw))
	if e != nil {
		return e
	}
	r.Header.Set("Authorization", "Bearer "+b.key)
	r.Header.Set("Content-Type", "application/json")
	res, e := b.client.Do(r)
	if e != nil {
		return errors.New("backend connection failed")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("backend HTTP %d", res.StatusCode)
	}
	if result != nil {
		return json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(result)
	}
	return nil
}
func menu() [][]Button {
	return [][]Button{
		{{"📖 جزءخوانی", "list:juz:0"}, {"📚 حزب‌خوانی", "list:hizb:0"}},
		{{"📄 صفحه‌خوانی", "list:page:0"}},
		{{"🔖 رزروهای من", "mine"}, {"📊 گزارش ختم", "status"}},
	}
}
func chunks(s string) []string {
	var out []string
	for utf8.RuneCountInString(s) > 3000 {
		n := 0
		for i := range s {
			if n == 3000 {
				out = append(out, s[:i])
				s = s[i:]
				break
			}
			n++
		}
	}
	if s != "" {
		out = append(out, s)
	}
	return out
}
func (b *Bot) send(ctx context.Context, chat, text string, buttons [][]Button) error {
	parts := chunks(text)
	for i, p := range parts {
		payload := map[string]any{"chat_id": chat, "text": p}
		if i == len(parts)-1 && len(buttons) > 0 {
			payload["reply_markup"] = map[string]any{"inline_keyboard": buttons}
		}
		if e := b.call(ctx, "sendMessage", payload, nil); e != nil {
			return e
		}
	}
	return nil
}
const pageSize = 8

func fa(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' { return '۰' + r - '0' }
		return r
	}, s)
}

func progress(r Response) string {
	const total=6236
	read:=min(total,max(0,r.Read))
	reserved:=min(total-read,max(0,r.Reserved))
	return fa(fmt.Sprintf("ختم شماره %d | %.1f درصد\n✅ تلاوت‌شده: %d از %d آیه\n🔖 رزروشده: %d آیه\nآزاد: %d آیه\nختم‌های کامل: %d",r.Cycle,float64(read)*100/total,read,total,reserved,total-read-reserved,r.Completed))
}
func welcomeText(r Response, theme occasion) string {
	return "🌿 به هم‌تلاوت خوش آمدید\n\n" + theme.message + "\n\n" + progress(r) + "\n\nسهم خود را از قرآن انتخاب کنید؛ پس از تلاوت، پایان آن را در «رزروهای من» ثبت کنید."
}

func options(resp Response, k string, offset int) (string, [][]Button) {
	if len(resp.Options) == 0 {
		return "در این نوع قرائت، محدوده آزادی باقی نمانده است. نوع دیگری را انتخاب کنید. 🌿", menu()
	}
	if offset < 0 || offset >= len(resp.Options) { offset = 0 }
	end := min(offset+pageSize, len(resp.Options))
	var buttons [][]Button
	var row []Button
	var text strings.Builder
	fmt.Fprintf(&text, "📖 انتخاب %s\n\n", labels[k])
	for _, o := range resp.Options[offset:end] {
		fmt.Fprintf(&text, "• %s\n", fa(o.Label))
		row = append(row, Button{fa(fmt.Sprintf("%s %d", labels[k], o.Number)), fmt.Sprintf("preview:%s:%d:%d:%d", k, resp.Cycle, o.Number, o.Start)})
		if len(row) == 2 { buttons = append(buttons, row); row = nil }
	}
	if len(row) > 0 { buttons = append(buttons, row) }
	fmt.Fprintf(&text, "\n%s\nشماره موردنظر را انتخاب کنید.", fa(fmt.Sprintf("نمایش %d تا %d از %d محدوده آزاد", offset+1, end, len(resp.Options))))
	var nav []Button
	if offset > 0 { nav = append(nav, Button{"◀ قبلی", fmt.Sprintf("list:%s:%d", k, max(0, offset-pageSize))}) }
	if end < len(resp.Options) { nav = append(nav, Button{"بعدی ▶", fmt.Sprintf("list:%s:%d", k, end)}) }
	if len(nav) > 0 { buttons = append(buttons, nav) }
	if len(resp.Options) > pageSize*2 {
		buttons = append(buttons, []Button{{"رفتن به شماره دیگر", "jump:"+k+":0"}})
	}
	buttons = append(buttons, []Button{{"🏠 منوی اصلی", "menu"}})
	return text.String(), buttons
}

// Show ranges of available options, not ranges of unavailable reserved numbers.
func jumpOptions(resp Response, k string, offset int) (string, [][]Button) {
	if len(resp.Options) == 0 { return options(resp,k,0) }
	const chunk = pageSize*5
	if offset < 0 || offset >= len(resp.Options) { offset = 0 }
	var buttons [][]Button
	var row []Button
	end := min(offset+chunk*8,len(resp.Options))
	for i := offset; i < end; i += chunk {
		last := min(i+chunk,len(resp.Options))-1
		row = append(row, Button{fa(fmt.Sprintf("%d تا %d",resp.Options[i].Number,resp.Options[last].Number)),fmt.Sprintf("list:%s:%d",k,i)})
		if len(row)==2 { buttons=append(buttons,row); row=nil }
	}
	if len(row)>0 { buttons=append(buttons,row) }
	var nav []Button
	if offset>0 { nav=append(nav,Button{"◀ قبلی",fmt.Sprintf("jump:%s:%d",k,max(0,offset-chunk*8))}) }
	if end<len(resp.Options) { nav=append(nav,Button{"بعدی ▶",fmt.Sprintf("jump:%s:%d",k,end)}) }
	if len(nav)>0 { buttons=append(buttons,nav) }
	buttons=append(buttons,[]Button{{"🏠 منوی اصلی","menu"}})
	return "🔎 بازه شماره‌های آزاد را انتخاب کنید.",buttons
}

func preview(resp Response, q Request) (string, [][]Button) {
	if resp.Cycle == q.Cycle {
		for i,o := range resp.Options {
			if o.Number == q.Number && o.Start == q.ID {
				return "📖 انتخاب شما\n\n"+fa(o.Label)+"\n\n"+fa(fmt.Sprintf("تعداد آیات: %d",o.End-o.Start))+"\n\nبرای ثبت این سهم، رزرو را تأیید کنید.", [][]Button{
					{{"✅ تأیید رزرو",fmt.Sprintf("reserve:%s:%d:%d:%d",q.Kind,q.Cycle,q.Number,q.ID)}},
					{{"بازگشت به فهرست",fmt.Sprintf("list:%s:%d",q.Kind,i/pageSize*pageSize)},{"🏠 منوی اصلی","menu"}},
				}
			}
		}
	}
	text,buttons := options(resp,q.Kind,0)
	return "این محدوده دیگر در دسترس نیست یا دوره تغییر کرده است.\n\n"+text,buttons
}
func (b *Bot) handleUpdate(ctx context.Context, u Update) error {
	var chat Chat
	var user User
	var data string
	if u.Callback != nil {
		chat = u.Callback.Message.Chat
		user = u.Callback.From
		data = u.Callback.Data
		
	} else if u.Message != nil {
		chat = u.Message.Chat
		user = u.Message.From
		cmd := strings.Fields(u.Message.Text)
		if len(cmd) == 0 {
			return nil
		}
		switch strings.Split(cmd[0], "@")[0] {
		case "/id":
			data = "id"
		case "/start":
			data = "welcome"
		case "/menu", "هم‌آیه", "هم‌آیه‌", "هم‌تلاوت", "همتلاوت":
			data = "menu"
		case "/report":
			data = "status"
		case "/mine":
			data = "mine"
		default:
			return nil
		}
	} else {
		return nil
	}
	if chat.ID == "" || user.ID == "" {
		return nil
	}
	if data=="id" {
		return b.send(ctx,string(chat.ID),"شناسه گفتگو: "+string(chat.ID),nil)
	}
	if chat.Type!="private" {
		if u.Callback!=nil {
			_ = b.call(ctx,"answerCallbackQuery",map[string]any{"callback_query_id":u.Callback.ID,"text":"برای انتخاب و رزرو، بازوی هم‌تلاوت را در گفتگوی خصوصی باز کنید.","show_alert":true},nil)
		}
		return nil
	}
	if u.Callback!=nil { _=b.call(ctx,"answerCallbackQuery",map[string]string{"callback_query_id":u.Callback.ID},nil) }
	privateChat:=string(chat.ID)
	group, action, handled, err:=b.resolveGroup(ctx,privateChat,string(user.ID),data)
	if err!=nil{return err}
	if handled{return nil}
	data=action
	q := Request{Group: group.ID, User: string(user.ID), Name: strings.Join(strings.Fields(user.First + " " + user.Last)," "), Event: strconv.FormatInt(u.ID, 10)}
	if q.Name == "" {
		q.Name = "یکی از همراهان"
	}
	if utf8.RuneCountInString(q.Name) > 50 {
		q.Name = string([]rune(q.Name)[:50])
	}
	parts := strings.Split(data, ":")
	q.Action = parts[0]
	offset := 0
	switch q.Action {
	case "menu", "welcome":
		q.Action = "status"
	case "status", "mine":
	case "undo_list":
		if len(parts)!=2{return nil};var e error;offset,e=strconv.Atoi(parts[1]);if e!=nil||offset<0{return nil};q.Action="mine"
	case "list", "jump":
		if len(parts) != 3 || labels[parts[1]] == "" {
			return nil
		}
		q.Kind = parts[1]
		offset, _ = strconv.Atoi(parts[2])
		q.Action = "list"
	case "reserve", "preview":
		if len(parts) != 5 || labels[parts[1]] == "" {
			return nil
		}
		q.Kind = parts[1]
		var e error
		q.Cycle, e = strconv.Atoi(parts[2])
		if e != nil {
			return nil
		}
		q.Number, e = strconv.Atoi(parts[3])
		if e != nil {
			return nil
		}
		q.ID, e = strconv.Atoi(parts[4])
		if e != nil {
			return nil
		}
		if parts[0] == "preview" { q.Action = "list" }
	case "study","audio":
		if len(parts)!=3{return nil}
		var e error
		q.ID,e=strconv.Atoi(parts[1]);if e!=nil||q.ID<=0{return nil}
		offset,e=strconv.Atoi(parts[2]);if e!=nil||offset<0{return nil}
		q.Action="reader"
	case "read", "cancel","undo_preview","undo","extend":
		if len(parts) != 2 {
			return nil
		}
		var e error
		q.ID, e = strconv.Atoi(parts[1])
		if e != nil {
			return nil
		}
	default:
		return nil
	}
	var res Response
	if e := b.backend(ctx, "POST", "/api/action", q, &res); e != nil {
		return e
	}
	text, buttons := fa(res.Message), menu()
	if res.Cycle==0 {
		return b.send(ctx,privateChat,"این گروه دیگر فعال نیست.",[][]Button{{{"انتخاب گروه","groups"}}})
	}
	if q.Action=="reader" && res.ReaderID>0 {
		return b.showReading(ctx,privateChat,group.ID,res,offset,parts[0]=="audio",false)
	}
	if q.Action=="reserve" && res.ReaderID>0 && len(res.ReaderPages)>0 {
		return b.showReading(ctx,privateChat,group.ID,res,0,false,true)
	}
	if data=="welcome" {
		theme:=themeFor(time.Now())
		return b.sendWithArt(ctx,privateChat,group.Title+"\n\n"+welcomeText(res,theme),scopeButtons(group.ID,menu()),theme.art)
	}
	if data == "menu" {
		text = "🌿 "+group.Title+"\n\n" + progress(res) + "\n\nنوع قرائت را انتخاب کنید."
	}
	if q.Action == "list" {
		switch parts[0] {
		case "preview":
			text, buttons = preview(res, q)
		case "jump":
			text, buttons = jumpOptions(res,q.Kind,offset)
		default:
			text, buttons = options(res, q.Kind, offset)
		}
	}
	if q.Action == "reserve" {
		text = strings.Replace(text, "✅ رزرو شد: ", "✅ سهم قرائت شما ثبت شد\n\n", 1)
	}
	if q.Action=="extend" && res.ExpiresAt>0 {text+="\n"+deadlineText(res.ExpiresAt)+"\n"+deadlinePolicy(res.Extended);buttons=[][]Button{{{"رزروهای من","mine"}},{{"منوی اصلی","menu"}}}}
	if q.Action=="undo_preview" && res.UndoID>0 {
       buttons=[][]Button{{{"بله، آزاد شود",fmt.Sprintf("undo:%d",res.UndoID)}},{{"انصراف","mine"}}}
    }
    if q.Action=="read" && res.UndoID>0 {
       buttons=append([][]Button{{{"↩️ اشتباهی تأیید کردم",fmt.Sprintf("undo_preview:%d",res.UndoID)}}},buttons...)
    }
    if q.Action=="mine" && parts[0]=="undo_list" {
       text,buttons=undoOptions(res,offset)
    } else if q.Action == "mine" {
		buttons = nil
		text = "🔖 رزروهای من | "+group.Title
		read:=0
		for _, v := range res.Entries {
			if v.Status=="read" {read+=v.End-v.Start}
			if v.Status == "reserved" {
				text += fa(fmt.Sprintf("\n\n📖 %s\n%d آیه", v.Label, v.End-v.Start))
				if v.ExpiresAt>0{text+="\n"+deadlineText(v.ExpiresAt)}
				if v.Extended{text+=" | تمدید شده"}else if v.ExpiresAt>0{buttons=append(buttons,[]Button{{fa(fmt.Sprintf("⏳ تمدید %s %d",labels[v.Kind],v.Number)),fmt.Sprintf("extend:%d",v.ID)}})}
				buttons = append(buttons, []Button{{fa(fmt.Sprintf("📖 مطالعه: %s %d",labels[v.Kind],v.Number)),fmt.Sprintf("study:%d:0",v.ID)}})
				buttons = append(buttons, []Button{{fa(fmt.Sprintf("✅ خواندم: %s %d", labels[v.Kind], v.Number)), fmt.Sprintf("read:%d", v.ID)}, {"لغو رزرو", fmt.Sprintf("cancel:%d", v.ID)}})
			}
		}
		if len(buttons) == 0 {text += "\nرزرو فعال ندارید."}
        if read>0 {buttons=append(buttons,[]Button{{"↩️ اصلاح تلاوت ثبت‌شده","undo_list:0"}})}
		for _,v:=range res.Entries{if v.Status=="reserved"&&v.ExpiresAt>0{text+="\n\nاگر تا پایان مهلت تلاوت را ثبت نکنید و مهلت را تمدید نکنید، محدوده خودکار آزاد می‌شود. هر رزرو فقط یک بار قابل تمدید است.";break}}
		text+=fa(fmt.Sprintf("\n\nآیات تلاوت‌شده شما در این ختم: %d",read))
		buttons = append(buttons, []Button{{"منوی اصلی", "menu"}})
	}
	if data!="menu" && q.Action!="mine" {text=group.Title+"\n\n"+text}
	return b.send(ctx,privateChat,text,scopeButtons(group.ID,buttons))
}
func undoOptions(r Response,offset int)(string,[][]Button){
 var items []Entry
 for _,v:=range r.Entries{if v.Status=="read"{items=append(items,v)}}
 if len(items)==0{return "تلاوت ثبت‌شده‌ای در ختم جاری ندارید.",[][]Button{{{"رزروهای من","mine"}}}}
 if offset>=len(items){offset=((len(items)-1)/8)*8}
 end:=min(offset+8,len(items))
 text:=fa(fmt.Sprintf("↩️ اصلاح تلاوت ثبت‌شده\nختم شماره %d | %d تا %d از %d\nمحدوده اشتباه را انتخاب کنید.",r.Cycle,offset+1,end,len(items)))
 var rows [][]Button
 for _,v:=range items[offset:end]{rows=append(rows,[]Button{{fa(v.Label),fmt.Sprintf("undo_preview:%d",v.ID)}})}
 var nav []Button
 if offset>0{nav=append(nav,Button{"قبلی",fmt.Sprintf("undo_list:%d",max(0,offset-8))})}
 if end<len(items){nav=append(nav,Button{"بعدی",fmt.Sprintf("undo_list:%d",end)})}
 if len(nav)>0{rows=append(rows,nav)}
 return text,append(rows,[]Button{{"رزروهای من","mine"}})
}
func (b *Bot) outbox(ctx context.Context) {
	var msgs []Outbox
	if e := b.backend(ctx, "GET", "/api/outbox", nil, &msgs); e != nil {
		log.Print(e)
		return
	}
	for _, m := range msgs {
		var e error
		// Discard queued legacy reports; the persistent dashboard supersedes them.
		if m.DeleteMessageID!="" {
			if n,err:=strconv.ParseInt(m.DeleteMessageID,10,64);err!=nil||n<=0{log.Print("invalid dashboard cleanup job");continue}else{e=b.call(ctx,"deleteMessage",map[string]any{"chat_id":m.Group,"message_id":n},nil)}
		} else if m.PrivateUser!="" {
			e=b.send(ctx,m.PrivateUser,fa(m.Message),nil)
		} else if !strings.HasPrefix(m.Message,"گزارش روزانه") && !strings.HasPrefix(m.Message,"📖 هم‌تلاوت | ختم") && !strings.HasPrefix(m.Message,"📖 گزارش ختم شماره") {
			e=b.send(ctx,m.Group,fa(m.Message),nil)
		}
		if e != nil {
			log.Print(e)
			continue
		}
		if e := b.backend(ctx, "POST", "/api/ack", map[string]int{"ID": m.ID}, nil); e != nil {
			log.Print(e)
		}
	}
}
// Run polls Bale until ctx is cancelled. The backend remains independently available.
func Run(ctx context.Context, token, addr, key string) {
	b := &Bot{base:strings.TrimRight(env("BALE_API_BASE", "https://tapi.bale.ai"), "/") + "/bot" + token, api:strings.TrimRight(addr, "/"), key:key, client:&http.Client{Timeout: 45 * time.Second}}
	var offset int64
	log.Print("Bale bot: starting long polling")
	// Long polling requires no existing webhook. Disable it explicitly only when requested.
	if env("DELETE_WEBHOOK", "false") == "true" {
		if e := b.call(ctx, "deleteWebhook", map[string]any{}, nil); e != nil {
			log.Print("Bale bot: ", e)
			return
		}
	}
	go func() {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		b.syncDashboards(ctx)
		ticks:=0
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				b.outbox(ctx)
				ticks++
				if ticks%2==0 {b.syncDashboards(ctx)}
			}
		}
	}()
	connected := false
	for ctx.Err() == nil {
		var updates []Update
		e := b.call(ctx, "getUpdates", map[string]any{"offset": offset, "timeout": 25}, &updates)
		if e != nil {
			connected = false
			log.Print(e)
			select {
			case <-ctx.Done():
				return
			case <-time.After(4 * time.Second):
			}
			continue
		}
		if !connected {
			log.Print("Bale bot: polling connected")
			connected = true
		}
		for _, u := range updates {
			if e = b.handle(ctx, u); e != nil {
				log.Print(e)
				break
			}
			offset = u.ID + 1
		}
		if e != nil || len(updates) == 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
		}
	}
}
