package main
import (
 "net/http"
 "strings"
 "sync"
 "unicode/utf8"
 "net/url"
 "hamayeh/backend/internal/balebot"
)
var copyLock sync.Mutex
func(s *server) loadCopy()error{
 rows,e:=s.db.Query("SELECT key,value FROM bot_copy")
 if e!=nil{return e}
 defer rows.Close()
 m:=map[string]string{}
 for rows.Next(){var k,v string;if e=rows.Scan(&k,&v);e!=nil{return e};m[k]=v}
 if e=rows.Err();e!=nil{return e}
 balebot.SetCopy(m)
 return nil
}
func(s *server) saveCopy(w http.ResponseWriter,r *http.Request){
 copyLock.Lock()
 defer copyLock.Unlock()
 m:=map[string]string{}
 for _,f:=range balebot.Fields{
  key:="copy_"+f.Key
  v:=strings.TrimSpace(strings.ReplaceAll(r.PostForm.Get(key),"\r\n","\n"))
  if !r.PostForm.Has(key)||!utf8.ValidString(v)||utf8.RuneCountInString(v)>240{http.Error(w,"متن نامعتبر یا بیش از ۲۴۰ نویسه است.",400);return}
  if v!="" && v!=f.Default{m[f.Key]=v}
 }
 tx,e:=s.db.Begin()
 if e!=nil{http.Error(w,"Database error",500);return}
 defer tx.Rollback()
 if _,e=tx.Exec("DELETE FROM bot_copy");e==nil{
  for k,v:=range m{if _,e=tx.Exec("INSERT INTO bot_copy(key,value) VALUES(?,?)",k,v);e!=nil{break}}
 }
 if e==nil{e=tx.Commit()}
 if e!=nil{http.Error(w,"Database error",500);return}
 balebot.SetCopy(m)
 http.Redirect(w,r,"/?saved=1&group="+url.QueryEscape(r.PostForm.Get("group"))+"#copy",303)
}
