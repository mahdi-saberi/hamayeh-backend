package balebot

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log"
	"strconv"
	"time"
)

type dashboardState struct {
	Group,Title,MessageID,Digest string
	Pinned,Daily bool
	Cycle,Read,Reserved,Completed int
}

func dashboardText(d dashboardState,now time.Time) string {
	text:="📖 هم‌تلاوت | "+d.Title+"\n\n"+progress(Response{Cycle:d.Cycle,Read:d.Read,Reserved:d.Reserved,Completed:d.Completed})
	if d.Daily {text+="\n\n"+themeFor(now).message}
	return text+"\n\nبرای مشارکت و گزارش شخصی، در گفت‌وگوی خصوصی بازو /start را بزنید.\nhttps://ble.ir/"+env("BALE_BOT_USERNAME","hamtalavat_bot")
}

// Only this background worker edits dashboard messages; no group menu is sent.
// Save the message ID before attempting pin so a permissions failure cannot cause duplicates.
func (b *Bot) syncDashboards(ctx context.Context) {
	var states []dashboardState
	if err:=b.backend(ctx,"GET","/api/dashboards",nil,&states);err!=nil{log.Print(err);return}
	for _,d:=range states {
		work,cancel:=context.WithTimeout(ctx,25*time.Second)
		if err:=b.syncDashboard(work,d);err!=nil{log.Printf("dashboard: %v",err)}
		cancel()
	}
}
func (b *Bot) syncDashboard(ctx context.Context,d dashboardState) error {
	text:=dashboardText(d,time.Now())
	digest:=fmt.Sprintf("%x",sha256.Sum256([]byte(text)))
	if d.MessageID=="" {
		var result struct{MessageID ID `json:"message_id"`}
		if err:=b.call(ctx,"sendMessage",map[string]any{"chat_id":d.Group,"text":text,"disable_notification":true},&result);err!=nil{return err}
		if result.MessageID=="" {return fmt.Errorf("dashboard message ID missing")}
		d.MessageID=string(result.MessageID)
		d.Digest=digest
		if err:=b.backend(ctx,"POST","/api/dashboard",d,nil);err!=nil{return err}
	} else if d.Digest!=digest {
		if err:=b.call(ctx,"editMessageText",map[string]any{"chat_id":d.Group,"message_id":messageNumber(d.MessageID),"text":text},nil);err!=nil {
			// Don't create another message on a transient error or missing permissions.
			// Admin can reset the saved ID after verifying the old message was deleted.
			return err
		}
		d.Digest=digest
		if err:=b.backend(ctx,"POST","/api/dashboard",d,nil);err!=nil{return err}
	}
	if !d.Pinned {
		if err:=b.call(ctx,"pinChatMessage",map[string]any{"chat_id":d.Group,"message_id":messageNumber(d.MessageID),"disable_notification":true},nil);err!=nil{return err}
		d.Pinned=true
		return b.backend(ctx,"POST","/api/dashboard",d,nil)
	}
	return nil
}

func messageNumber(id string) int64 {n,_:=strconv.ParseInt(id,10,64);return n}
