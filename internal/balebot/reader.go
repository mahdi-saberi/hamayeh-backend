package balebot

import (
 "context"
 "fmt"
 "strings"
 "log"
 "time"
 "hamayeh/backend/internal/persiantime"
)

type readerPage struct {Page,Start,End int;Label string;Partial bool}
func readerURL(p readerPage) string {
 return fmt.Sprintf("%s/read?page=%d&start=%d&end=%d",strings.TrimRight(env("PUBLIC_BASE_URL","https://hamtalavat.darkube.ir"),"/"),p.Page,p.Start,p.End)
}
func (b *Bot) showReading(ctx context.Context,chat,group string,r Response,index int,audio,justReserved bool) error {
 if index<0||index>=len(r.ReaderPages){return b.send(ctx,chat,"صفحه موردنظر در این رزرو وجود ندارد.",scopeButtons(group,menu()))}
 p:=r.ReaderPages[index]
 if p.Page<1||p.Page>604{return b.send(ctx,chat,"شماره صفحه معتبر نیست.",scopeButtons(group,menu()))}
 caption:=fa(fmt.Sprintf("📖 %s\nصفحه %d از %d صفحه رزرو",p.Label,index+1,len(r.ReaderPages)))
 if justReserved{caption="✅ سهم قرائت شما رزرو شد.\n\n"+caption}
 if p.Partial{caption+="\nفقط آیات مشخص‌شده در عنوان را تلاوت کنید؛ تصویر کل صفحه است."}
 if r.ExpiresAt>0{caption+="\n\n"+deadlineText(r.ExpiresAt)+"\n"+deadlinePolicy(r.Extended)}
 caption+="\nمنبع: myQuran CDN"
 var rows [][]Button
 var nav []Button
 if index>0{nav=append(nav,Button{"صفحه قبلی",fmt.Sprintf("study:%d:%d",r.ReaderID,index-1)})}
 if index+1<len(r.ReaderPages){nav=append(nav,Button{"صفحه بعدی",fmt.Sprintf("study:%d:%d",r.ReaderID,index+1)})}
 if len(nav)>0{rows=append(rows,nav)}
 rows=append(rows,[]Button{{"🎧 پخش صوت ترتیل",fmt.Sprintf("audio:%d:%d",r.ReaderID,index)}})
 if r.ExpiresAt>0&&!r.Extended{rows=append(rows,[]Button{{"⏳ تمدید مهلت",fmt.Sprintf("extend:%d",r.ReaderID)}})}
 // Only explicit user confirmation marks the full reserved range read.
 rows=append(rows,[]Button{{"✅ پایان کل رزرو",fmt.Sprintf("read:%d",r.ReaderID)}},[]Button{{"رزروهای من","mine"}})
 scoped:=scopeButtons(group,rows)
 link:=readerURL(p)
 if audio {
  if !p.Partial {
   url:=fmt.Sprintf("https://cdn.myquran.com/audio/page/%d.mp3",p.Page)
   if e:=b.call(ctx,"sendAudio",map[string]any{"chat_id":chat,"audio":url,"caption":fa(fmt.Sprintf("ترتیل صفحه %d | منبع: myQuran",p.Page))},nil);e==nil{return nil}else{log.Printf("page audio: %v",e)}
  }
  return b.send(ctx,chat,"🎧 پخش صوت محدوده انتخابی در قرآن‌خوان:\n"+link,scoped)
 }
 caption+="\n\nمشاهده با کیفیت اصلی و پخش صوت:\n"+link
 url:=fmt.Sprintf("https://cdn.myquran.com/img/page/%d.png",p.Page)
 if e:=b.call(ctx,"sendPhoto",map[string]any{"chat_id":chat,"photo":url,"caption":caption,"reply_markup":map[string]any{"inline_keyboard":scoped}},nil);e==nil{return nil}else{log.Printf("page photo: %v",e)}
 return b.send(ctx,chat,caption,scoped)
}

func deadlineText(unix int64)string{
 mins:=(unix-time.Now().Unix()+59)/60
 if mins<=0{return "⏳ مهلت رزرو پایان یافته است."}
 var s string
 if mins>=1440{s=fmt.Sprintf("%d روز و %d ساعت",mins/1440,(mins%1440)/60)}else if mins>=60{s=fmt.Sprintf("%d ساعت و %d دقیقه",mins/60,mins%60)}else{s=fmt.Sprintf("%d دقیقه",mins)}
 return "⏳ تا "+persiantime.Format(unix)+" برای تلاوت و ثبت آن فرصت دارید.\nزمان باقی‌مانده: "+fa(s)
}

func deadlinePolicy(extended bool)string{
 if extended{return "مهلت این رزرو قبلاً تمدید شده است. اگر تا پایان مهلت تلاوت را ثبت نکنید، محدوده خودکار آزاد می‌شود."}
 return "اگر تا پایان مهلت موفق به ثبت تلاوت نشوید و مهلت را تمدید نکنید، محدوده به‌صورت خودکار آزاد می‌شود. امکان یک بار تمدید دارید."
}
