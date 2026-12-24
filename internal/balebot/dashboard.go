package balebot

import (
 "context"
 "crypto/sha256"
 "fmt"
 "log"
 "strconv"
 "strings"
 "time"
 "unicode/utf8"
)
type dashboardState struct {
 Group,Title,MessageID,Digest,ArtKey,OldMessageID string
 Pinned,Daily bool
 Cycle,Read,Reserved,Completed int
}
func dashboardText(d dashboardState,now time.Time) string {
 const total=6236
 title:=strings.TrimSpace(d.Title)
 if utf8.RuneCountInString(title)>70 {title=string([]rune(title)[:70])}
 heading:="📖 هم‌تلاوت"
 if title!="" && title!="هم‌تلاوت" && title!="هم تلاوت" && title!="همتلاوت"{heading+=" | "+title}
 read:=min(total,max(0,d.Read));reserved:=min(total-read,max(0,d.Reserved))
 text:=heading+"\n"+Copy("intent")+"\n\n"+Copy("join")+"\n\n"+
 fa(fmt.Sprintf("📖 ختم شماره %d\n%.1f٪ تلاوت شده\n\n✅ %d آیه تلاوت‌شده\n🔖 %d آیه رزروشده\n⏳ %d آیه باقی‌مانده",d.Cycle,float64(read)*100/total,read,reserved,total-read))
 if reserved>0{text+="\n"+fa(fmt.Sprintf("▫️ %d آیه آزاد",total-read-reserved))}
 if d.Completed>0{text+="\n"+fa(fmt.Sprintf("ختم‌های کامل: %d",d.Completed))}
 if d.Daily{text+="\n\n"+themeFor(now).message}
 if utf8.RuneCountInString(text)>900{text=string([]rune(text)[:897])+"…"}
 return text
}
// Three local-time slots: 06:00, 14:00, 22:00. Until dawn, retain the previous evening's art.
// Occasion text may update at midnight independently.
func dashboardArt(d dashboardState,now time.Time) string {
 t:=now.In(time.FixedZone("Tehran",12600))
 if t.Hour()<6 {t=t.AddDate(0,0,-1);t=time.Date(t.Year(),t.Month(),t.Day(),22,0,0,0,t.Location())}
 theme:=everyday
 if d.Daily{theme=themeFor(t)}
 return devotionalArt(theme,t)
}
func (b *Bot) syncDashboards(ctx context.Context) {
 var states []dashboardState
 if err:=b.backend(ctx,"GET","/api/dashboards",nil,&states);err!=nil{log.Print(err);return}
 for _,d:=range states {
  work,cancel:=context.WithTimeout(ctx,60*time.Second)
  if err:=b.syncDashboard(work,d);err!=nil{log.Printf("dashboard: %v",err)}
  cancel()
 }
}
func (b *Bot) syncDashboard(ctx context.Context,d dashboardState) error {
 return b.syncDashboardAt(ctx,d,time.Now())
}
func (b *Bot) syncDashboardAt(ctx context.Context,d dashboardState,now time.Time) error {
 text,art:=dashboardText(d,now),dashboardArt(d,now)
 link:=PublicURL(b.key,d.Group)
 buttons:=[][]Button{{{"👋 عضویت و شروع بازو",StartURL(d.Group,"welcome")}},{{"📖 انتخاب سهم و وضعیت ختم",link}},{{"🔖 سهم‌های من / ثبت تلاوت",StartURL(d.Group,"mine")}}}
 digest:=fmt.Sprintf("%x",sha256.Sum256([]byte(text+link+StartURL(d.Group,"welcome")+"v2")))
 save:=func()error{return b.backend(ctx,"POST","/api/dashboard",d,nil)}
 // Finish a previously started replacement before sending any new photo.
 finish:=func()error{
  if !d.Pinned {
   if err:=b.call(ctx,"pinChatMessage",map[string]any{"chat_id":d.Group,"message_id":messageNumber(d.MessageID),"disable_notification":true},nil);err!=nil{return err}
   d.Pinned=true;if err:=save();err!=nil{return err}
  }
  if d.OldMessageID!=""{
   if err:=b.call(ctx,"deleteMessage",map[string]any{"chat_id":d.Group,"message_id":messageNumber(d.OldMessageID)},nil);err!=nil{return err}
   d.OldMessageID="";if err:=save();err!=nil{return err}
  }
  return nil
 }
 if d.MessageID!="" && (!d.Pinned||d.OldMessageID!="") {
  if err:=finish();err!=nil{return err}
 }
 if d.MessageID==""||d.ArtKey!=art {
  // Bale's media-edit support is not reliable for text-to-photo migration.
  // Create quietly, persist the two IDs, pin new, then delete only our old message.
  id,err:=b.sendEmbeddedPhoto(ctx,d.Group,text,art,buttons,true);if err!=nil{return err}
  if id==""{return fmt.Errorf("dashboard photo ID missing")}
  d.OldMessageID=d.MessageID;d.MessageID=id;d.ArtKey=art;d.Digest=digest;d.Pinned=false
  if err:=save();err!=nil{return err}
  return finish()
 }
 if d.Digest!=digest {
  if err:=b.call(ctx,"editMessageCaption",map[string]any{"chat_id":d.Group,"message_id":messageNumber(d.MessageID),"caption":text,"reply_markup":map[string]any{"inline_keyboard":buttons}},nil);err!=nil{return err}
  d.Digest=digest;return save()
 }
 return nil
}
func messageNumber(id string) int64 {n,_:=strconv.ParseInt(id,10,64);return n}
