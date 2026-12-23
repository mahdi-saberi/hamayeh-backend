package balebot

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"time"
	"unicode/utf8"
)

//go:embed art/*.jpg
var artFS embed.FS

func (b *Bot) sendPhoto(ctx context.Context, chat, caption, art string, buttons [][]Button) error {
 _,err:=b.sendEmbeddedPhoto(ctx,chat,caption,art,buttons,false)
 return err
}
func (b *Bot) sendEmbeddedPhoto(ctx context.Context, chat, caption, art string, buttons [][]Button,quiet bool) (string,error) {
	image, err := artFS.ReadFile("art/"+art+".jpg")
	if err != nil { return "",errors.New("bot picture unavailable") }
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if err = w.WriteField("chat_id", chat); err != nil { return "",err }
	if err = w.WriteField("caption", caption); err != nil { return "",err }
	if quiet {if err=w.WriteField("disable_notification","true");err!=nil{return "",err}}
	if len(buttons) > 0 {
		markup,err := json.Marshal(map[string]any{"inline_keyboard":buttons})
		if err != nil { return "",err }
		if err = w.WriteField("reply_markup",string(markup)); err != nil { return "",err }
	}
	p,err := w.CreateFormFile("photo",art+".jpg")
	if err != nil { return "",err }
	if _,err = p.Write(image); err != nil { return "",err }
	if err = w.Close(); err != nil { return "",err }
	ctx,cancel := context.WithTimeout(ctx,20*time.Second)
	defer cancel()
	r,err := http.NewRequestWithContext(ctx,"POST",b.base+"/sendPhoto",&buf)
	if err != nil { return "",errors.New("invalid Bale photo request") }
	r.Header.Set("Content-Type",w.FormDataContentType())
	res,err := b.client.Do(r)
	if err != nil { return "",errors.New("Bale photo connection failed") }
	defer res.Body.Close()
	if res.StatusCode != 200 { return "",fmt.Errorf("Bale sendPhoto HTTP %d",res.StatusCode) }
	var result struct{ OK bool; Result struct{MessageID ID `json:"message_id"`} }
	if err = json.NewDecoder(io.LimitReader(res.Body,4<<20)).Decode(&result); err != nil || !result.OK {
		return "",errors.New("Bale sendPhoto rejected request")
	}
	notePrivateSend(ctx,result.Result.MessageID)
	return string(result.Result.MessageID),nil
}

// Always keep the text and interactive menu available if media fails.
func (b *Bot) sendWithArt(ctx context.Context, chat,text string,buttons [][]Button,art string) error {
	if utf8.RuneCountInString(text) <= 900 {
		if err := b.sendPhoto(ctx,chat,text,art,buttons); err == nil { return nil } else { log.Print(err) }
	} else {
		if err := b.sendPhoto(ctx,chat,"",art,nil); err != nil { log.Print(err) }
	}
	return b.send(ctx,chat,text,buttons)
}
