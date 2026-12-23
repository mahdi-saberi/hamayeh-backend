package balebot

import (
 "context"
 "log"
 "strconv"
 "strings"
 "time"
)

// Each private conversation has one active screen, potentially split into messages,
// and optional audio. Nothing is deleted until the replacement has been sent.
type privateMessages struct {screen,audio []ID}
type privateFlow struct {sent bool; ids []ID}
type privateFlowKey struct{}
func notePrivateSend(ctx context.Context,id ID) {
 if f,ok:=ctx.Value(privateFlowKey{}).(*privateFlow);ok {
  f.sent=true
  if n,err:=strconv.ParseInt(string(id),10,64);err==nil&&n>0{f.ids=append(f.ids,id)}
 }
}
func flowInput(u Update)(chat string,source ID,audio,track bool){
 if u.Callback!=nil {
  m:=u.Callback.Message
  if m.Chat.Type!="private"||m.Chat.ID==""{return}
  data:=u.Callback.Data
  if strings.HasPrefix(data,"g:"){p:=strings.SplitN(data,":",3);if len(p)==3{data=p[2]}}
  return string(m.Chat.ID),m.MessageID,strings.HasPrefix(data,"audio:"),true
 }
 if u.Message==nil||u.Message.Chat.Type!="private"||u.Message.Chat.ID==""{return}
 words:=strings.Fields(u.Message.Text)
 if len(words)==0{return}
 switch strings.Split(words[0],"@")[0] {
 case "/start","/menu","/report","/mine","هم‌آیه","هم‌آیه‌","هم‌تلاوت","همتلاوت":
  return string(u.Message.Chat.ID),"",false,true
 }
 return
}
func (b *Bot) handle(ctx context.Context,u Update) error {
 chat,source,audio,track:=flowInput(u)
 if !track{return b.handleUpdate(ctx,u)}
 f:=&privateFlow{}
 err:=b.handleUpdate(context.WithValue(ctx,privateFlowKey{},f),u)
 if !f.sent{return err}
 b.flowMu.Lock()
 if b.flows==nil{b.flows=make(map[string]privateMessages)}
 prev:=b.flows[chat]
 // The runtime has sequential update processing; keep this cache bounded.
 if _,ok:=b.flows[chat];!ok&&len(b.flows)>=2048{for k:=range b.flows{delete(b.flows,k);break}}
 if err!=nil{
  // Preserve the last working menu if only part of the next message was sent.
  prev.screen=append(prev.screen,f.ids...)
  if len(prev.screen)>32{prev.screen=prev.screen[len(prev.screen)-32:]}
  b.flows[chat]=prev;b.flowMu.Unlock();return err
 }
 var cleanup []ID
 if audio {
  cleanup=append(cleanup,prev.audio...)
  // The page and all navigation buttons stay visible while listening.
  if source!=""{known:=false;for _,id:=range append(append([]ID{},prev.screen...),prev.audio...){if id==source{known=true;break}};if !known{prev.screen=append(prev.screen,source)}}
  b.flows[chat]=privateMessages{screen:prev.screen,audio:f.ids}
 }else{
  cleanup=append(cleanup,prev.screen...)
  cleanup=append(cleanup,prev.audio...)
  cleanup=append(cleanup,source)
  b.flows[chat]=privateMessages{screen:f.ids}
 }
 b.flowMu.Unlock()
 seen:=map[ID]bool{"":true}
 for _,id:=range f.ids{seen[id]=true}
 if audio {for _,id:=range prev.screen{seen[id]=true};seen[source]=true}
 for _,id:=range cleanup{
  if seen[id]{continue};seen[id]=true
  n,e:=strconv.ParseInt(string(id),10,64);if e!=nil||n<=0{continue}
  work,cancel:=context.WithTimeout(ctx,4*time.Second)
  e=b.call(work,"deleteMessage",map[string]any{"chat_id":chat,"message_id":n},nil)
  cancel()
  if e!=nil{log.Printf("private menu cleanup: %v",e)}
 }
 return nil
}
