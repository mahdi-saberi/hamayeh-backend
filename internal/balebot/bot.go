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
}
type Response struct {
	Announcement string
	Message string
	Cycle   int
	Read, Reserved, Completed int
	Options []Option
	Entries []Entry
}
type Outbox struct {
	ID             int
	Group, Message string
}
type Button struct {
	Text string `json:"text"`
	Data string `json:"callback_data"`
}
type Bot struct {
	base, api, key string
	client         *http.Client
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
	if res.StatusCode != 200 {
		return fmt.Errorf("Bale %s HTTP %d", method, res.StatusCode)
	}
	if e = json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&v); e != nil {
		return e
	}
	if !v.OK {
		return fmt.Errorf("Bale %s rejected request", method)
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
	const total = 6236
	read := min(total, max(0, r.Read))
	filled := read*10/total
	return fa(fmt.Sprintf("ختم شماره %d | %.1f%% خوانده شده\n%s%s\n%d آیه قرائت‌شده · %d آیه در رزرو", r.Cycle, float64(read)*100/total, strings.Repeat("■", filled), strings.Repeat("□", 10-filled), read, r.Reserved))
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
func (b *Bot) handle(ctx context.Context, u Update) error {
	var chat Chat
	var user User
	var data string
	if u.Callback != nil {
		chat = u.Callback.Message.Chat
		user = u.Callback.From
		data = u.Callback.Data
		_ = b.call(ctx, "answerCallbackQuery", map[string]string{"callback_query_id": u.Callback.ID}, nil)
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
	if data == "id" {
		return b.send(ctx, string(chat.ID), "شناسه گفتگو: " + string(chat.ID), nil)
	}
	if chat.Type == "private" {
		text := "🌿 به هم‌تلاوت خوش آمدید!\nبرای ختم جمعی، بازو را به گروه بله اضافه کنید و /start را در گروه بفرستید."
		if data == "welcome" {
			theme := themeFor(time.Now())
			return b.sendWithArt(ctx,string(chat.ID),theme.message+"\n\n"+text,nil,theme.art)
		}
		return b.send(ctx,string(chat.ID),text,nil)
	}
	q := Request{Group: string(chat.ID), User: string(user.ID), Name: strings.TrimSpace(user.First + " " + user.Last), Event: strconv.FormatInt(u.ID, 10)}
	if q.Name == "" {
		q.Name = "کاربر " + q.User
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
	case "read", "cancel":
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
	if res.Announcement != "" && (q.Action=="reserve" || q.Action=="read" || q.Action=="cancel") {
		return b.send(ctx,q.Group,fa(res.Announcement),nil)
	}
	text, buttons := fa(res.Message), menu()
	if res.Cycle == 0 {
		text := "🌿 به هم‌تلاوت خوش آمدید.\nاین گروه هنوز توسط مدیر فعال نشده است.\nبرای دریافت شناسه گروه، /id را ارسال کنید."
		if data == "welcome" {
			theme := themeFor(time.Now())
			return b.sendWithArt(ctx,q.Group,theme.message+"\n\n"+text,nil,theme.art)
		}
		return b.send(ctx,q.Group,text,nil)
	}
	if data == "welcome" {
		theme := themeFor(time.Now())
		return b.sendWithArt(ctx, q.Group, welcomeText(res, theme), menu(), theme.art)
	}
	if data == "menu" {
		text = "🌿 هم‌تلاوت\n\n" + progress(res) + "\n\nنوع قرائت را انتخاب کنید."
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
	if q.Action == "mine" {
		buttons = nil
		for _, v := range res.Entries {
			if v.Status == "reserved" {
				text += fa(fmt.Sprintf("\n\n📖 %s\n%d آیه", v.Label, v.End-v.Start))
				buttons = append(buttons, []Button{{fa(fmt.Sprintf("✅ خواندم: %s %d", labels[v.Kind], v.Number)), fmt.Sprintf("read:%d", v.ID)}, {"لغو رزرو", fmt.Sprintf("cancel:%d", v.ID)}})
			}
		}
		if len(buttons) == 0 {
			text += "\nرزرو فعال ندارید."
		}
		buttons = append(buttons, []Button{{"منوی اصلی", "menu"}})
	}
	return b.send(ctx, q.Group, text, buttons)
}
func (b *Bot) outbox(ctx context.Context) {
	var msgs []Outbox
	if e := b.backend(ctx, "GET", "/api/outbox", nil, &msgs); e != nil {
		log.Print(e)
		return
	}
	for _, m := range msgs {
		var e error
		theme := themeFor(time.Now())
		if strings.HasPrefix(m.Message, "گزارش روزانه") {
			text := theme.message+"\n\n"+fa(m.Message)
			if theme.art != "welcome" { e=b.sendWithArt(ctx,m.Group,text,nil,theme.art) } else { e=b.send(ctx,m.Group,text,nil) }
		} else {
			e = b.send(ctx, m.Group, fa(m.Message), nil)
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
	b := &Bot{strings.TrimRight(env("BALE_API_BASE", "https://tapi.bale.ai"), "/") + "/bot" + token, strings.TrimRight(addr, "/"), key, &http.Client{Timeout: 45 * time.Second}}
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
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				b.outbox(ctx)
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
