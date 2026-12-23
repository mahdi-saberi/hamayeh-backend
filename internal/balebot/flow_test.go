package balebot

import (
 "context"
 "encoding/json"
 "fmt"
 "net/http"
 "net/http/httptest"
 "reflect"
 "testing"
)
func TestPrivateFlowReplacement(t *testing.T){
 var calls []string
 next:=100
 reject:=false
 api:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  switch r.URL.Path{
  case "/api/groups":fmt.Fprint(w,`[{"ID":"456","Title":"ختم"}]`)
  case "/getChatMember":fmt.Fprint(w,`{"ok":true,"result":{"status":"member"}}`)
  case "/answerCallbackQuery":fmt.Fprint(w,`{"ok":true}`)
  case "/api/action":
   var q Request;_ = json.NewDecoder(r.Body).Decode(&q)
   if q.Action=="reader"{fmt.Fprint(w,`{"Cycle":1,"ReaderID":7,"ReaderPages":[{"Page":1,"Start":0,"End":7,"Label":"فاتحه"}]}`)}else{fmt.Fprint(w,`{"Cycle":1,"Message":"ok"}`)}
  case "/sendMessage","/sendPhoto","/sendAudio":
   calls=append(calls,r.URL.Path)
   if reject{fmt.Fprint(w,`{"ok":false}`);return}
   next++;fmt.Fprintf(w,`{"ok":true,"result":{"message_id":%d}}`,next)
  case "/deleteMessage":
   var p struct{ChatID string `json:"chat_id"`;MessageID int `json:"message_id"`}
   if err:=json.NewDecoder(r.Body).Decode(&p);err!=nil{t.Error(err)}
   if p.ChatID!="123"{t.Errorf("deleted wrong chat %q",p.ChatID)}
   calls=append(calls,fmt.Sprintf("delete:%d",p.MessageID));fmt.Fprint(w,`{"ok":true}`)
  default:t.Errorf("unexpected %s",r.URL.Path);w.WriteHeader(400)
  }
 }))
 defer api.Close()
 b:=&Bot{base:api.URL,api:api.URL,client:api.Client()}
 cb:=func(id ID,data,typ string)error{return b.handle(context.Background(),Update{Callback:&Callback{ID:"click",From:User{ID:"123"},Message:Message{MessageID:id,Chat:Chat{ID:"123",Type:typ}},Data:"g:456:"+data}})}
 want:=func(values ...string){t.Helper();if !reflect.DeepEqual(calls,values){t.Fatalf("calls=%v want %v",calls,values)};calls=nil}
 if err:=cb("90","menu","private");err!=nil{t.Fatal(err)}
 want("/sendMessage","delete:90")
 if err:=cb("101","study:7:0","private");err!=nil{t.Fatal(err)}
 want("/sendPhoto","delete:101")
 if err:=cb("102","audio:7:0","private");err!=nil{t.Fatal(err)}
 want("/sendAudio")
 if err:=cb("102","audio:7:0","private");err!=nil{t.Fatal(err)}
 want("/sendAudio","delete:103")
 reject=true
 if err:=cb("102","menu","private");err==nil{t.Fatal("expected send failure")}
 want("/sendMessage")
 reject=false
 if err:=cb("102","menu","private");err!=nil{t.Fatal(err)}
 want("/sendMessage","delete:102","delete:104")
 if err:=cb("105","menu","group");err!=nil{t.Fatal(err)}
 if len(calls)!=0{t.Fatalf("group message touched %v",calls)}
 if err:=b.handle(context.Background(),Update{Message:&Message{Chat:Chat{ID:"123",Type:"private"},From:User{ID:"123"},Text:"/menu"}});err!=nil{t.Fatal(err)}
 want("/sendMessage","delete:105")
}
