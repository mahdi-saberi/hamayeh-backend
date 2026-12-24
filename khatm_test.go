package main
import (
 "net/http/httptest"
 "net/url"
 "strings"
 "testing"
 "hamayeh/backend/internal/balebot"
)
func TestGroupPage(t *testing.T){
 s:=fixture(t)
 s.botKey="test-private-key"
 r:=httptest.NewRequest("GET","/k/test?kind=page",nil)
 w:=httptest.NewRecorder()
 r.SetPathValue("key","invalid")
 s.publicKhatm(w,r)
 if w.Code!=404{t.Fatal(w.Code)}
 r.SetPathValue("key",balebot.PublicID(s.botKey,"-1"))
 w=httptest.NewRecorder()
 s.publicKhatm(w,r)
 if w.Code!=200||!strings.Contains(w.Body.String(),"_page_1_1_0")||strings.Contains(w.Body.String(),s.botKey){t.Fatal("invalid group page",w.Code)}
}
func TestEditableGreeting(t *testing.T){
 s:=fixture(t)
 defer balebot.SetCopy(map[string]string{})
 v:=url.Values{}
 for _,f:=range balebot.Fields{v.Set("copy_"+f.Key,f.Default)}
 v.Set("copy_welcome","سلام همراه")
 r:=httptest.NewRequest("POST","/",strings.NewReader(v.Encode()))
 r.Header.Set("Content-Type","application/x-www-form-urlencoded")
 if err:=r.ParseForm();err!=nil{t.Fatal(err)}
 w:=httptest.NewRecorder()
 s.saveCopy(w,r)
 if w.Code!=303{t.Fatal(w.Code)}
 balebot.SetCopy(map[string]string{})
 if err:=s.loadCopy();err!=nil||balebot.Copy("welcome")!="سلام همراه"{t.Fatal("welcome was not persisted",err)}
}
