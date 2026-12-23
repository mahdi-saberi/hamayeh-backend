package main

import (
 "crypto/sha256"
 "encoding/json"
 "fmt"
 "net/http/httptest"
 "net/url"
 "strings"
 "testing"
 "time"
)
func TestDeadlineDefaultsAndExtension(t *testing.T){
 for _,tc:=range []struct{kind string;hours int}{{"juz",168},{"hizb",72},{"page",24}}{
  t.Run(tc.kind,func(t *testing.T){
   s:=fixture(t);now:=time.Now().Unix()
   r:=act(t,s,request{Action:"reserve",Kind:tc.kind,Number:1,Cycle:1,ID:0})
   if r.ExpiresAt<now+int64(tc.hours)*3600||r.ExpiresAt>now+int64(tc.hours)*3600+2{t.Fatalf("bad deadline %+v",r)}
   id,deadline:=r.ReaderID,r.ExpiresAt
   if x:=act(t,s,request{Action:"extend",ID:id,User:"other"});x.Extended{t.Fatal("other user extended")}
   if x:=act(t,s,request{Action:"extend",ID:id,Group:"-2"});x.Extended{t.Fatal("other group extended")}
   x:=act(t,s,request{Action:"extend",ID:id,Event:"extend"})
   if !x.Extended||x.ExpiresAt!=deadline+int64(tc.hours)*3600{t.Fatal("extension wrong")}
   act(t,s,request{Action:"extend",ID:id,Event:"extend"})
   act(t,s,request{Action:"extend",ID:id,Event:"second"})
   x=act(t,s,request{Action:"reader",ID:id})
   if x.ExpiresAt!=deadline+int64(tc.hours)*3600||!x.Extended{t.Fatal("extension repeated")}
  })
 }
}
func TestDeadlineReminderAndExpiry(t *testing.T){
 s:=fixture(t);s.botKey="key-123456789012345678901234"
 r:=act(t,s,request{Action:"reserve",Kind:"page",Number:1,Cycle:1,ID:0,User:"42"})
 id:=r.ReaderID
 now:=time.Now().Unix()
 if _,err:=s.db.Exec("UPDATE claim_deadlines SET expires_at=? WHERE claim_id=?",now+1800,id);err!=nil{t.Fatal(err)}
 act(t,s,request{Action:"status"})
 act(t,s,request{Action:"status"})
 req:=httptest.NewRequest("GET","/api/outbox",nil);req.Header.Set("Authorization","Bearer "+s.botKey);w:=httptest.NewRecorder();s.outbox(w,req)
 var msgs []struct{Group,PrivateUser,Message string}
 if err:=json.Unmarshal(w.Body.Bytes(),&msgs);err!=nil{t.Fatal(err)}
 n:=0
 for _,m:=range msgs{if m.PrivateUser!=""{n++;if m.PrivateUser!="42"||m.Group!="-1"{t.Fatal("wrong recipient")}}}
 if n!=1{t.Fatalf("reminders=%d",n)}
 if _,err:=s.db.Exec("UPDATE claim_deadlines SET expires_at=? WHERE claim_id=?",now-1,id);err!=nil{t.Fatal(err)}
 x:=act(t,s,request{Action:"read",ID:id,User:"42"})
 if x.Announcement!=""{t.Fatal("expired reservation read")}
 x=act(t,s,request{Action:"reserve",Kind:"page",Number:1,Cycle:1,ID:0,User:"43"})
 if x.ReaderID==0||x.ReaderID==id{t.Fatal("expired range not released")}
 if err:=s.db.QueryRow("SELECT count(*) FROM outbox_private").Scan(&n);err!=nil||n!=0{t.Fatalf("stale reminders %d %v",n,err)}
}
func TestDeadlineAdminSettingsAndMigration(t *testing.T){
 s:=fixture(t);s.botKey="key-123456789012345678901234";s.adminPassword="password-123456"
 a:=act(t,s,request{Action:"reserve",Kind:"page",Number:1,Cycle:1,ID:0})
 csrf:=fmt.Sprintf("%x",sha256.Sum256([]byte("csrf:"+s.botKey+":"+s.adminPassword)))
 v:=url.Values{"action":{"deadlines"},"group":{"-1"},"csrf":{csrf},"juz_hours":{"240"},"hizb_hours":{"48"},"page_hours":{"8"}}
 r:=httptest.NewRequest("POST","/",strings.NewReader(v.Encode()));r.Header.Set("Content-Type","application/x-www-form-urlencoded");r.SetBasicAuth("admin",s.adminPassword)
 w:=httptest.NewRecorder();s.admin(w,r);if w.Code!=303{t.Fatalf("admin settings %d %s",w.Code,w.Body.String())}
 b:=act(t,s,request{Action:"reserve",Kind:"page",Number:2,Cycle:1,ID:7})
 if b.ExpiresAt<time.Now().Unix()+8*3600-2||b.ExpiresAt>time.Now().Unix()+8*3600+2{t.Fatal("configured deadline missing")}
 x:=act(t,s,request{Action:"reader",ID:a.ReaderID})
 if x.ExpiresAt!=a.ExpiresAt{t.Fatal("existing deadline changed")}
 if _,err:=s.db.Exec("DELETE FROM claim_deadlines WHERE claim_id=?",a.ReaderID);err!=nil{t.Fatal(err)}
 now:=time.Now().Unix()
 if err:=initializeDeadlines(s.db,now);err!=nil{t.Fatal(err)}
 x=act(t,s,request{Action:"reader",ID:a.ReaderID})
 if x.ExpiresAt!=now+8*3600{t.Fatal("legacy reservation not given grace")}
}
