package main
import (
 _ "embed"
 "fmt"
 "html/template"
 "net/http"
 "strings"
 "hamayeh/backend/internal/balebot"
)

//go:embed khatm.html
var khatmHTML string

func digits(n any) string {
 return strings.Map(func(r rune) rune {if r>='0'&&r<='9'{return r-'0'+'۰'};return r},fmt.Sprint(n))
}
var khatmView=template.Must(template.New("khatm").Funcs(template.FuncMap{"fa":digits}).Parse(khatmHTML))
type shareCell struct{Number int;State,Link,Hint string}
type khatmData struct{
 Title,Intent,Join,Mine,Start,Kind,Percent string
 Cycle,Read,Free,Reserved,Count,Completed,Pages int
 Cells []shareCell
 History []string
}
func(s *server) publicKhatm(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Cache-Control","no-store")
 w.Header().Set("Referrer-Policy","no-referrer")
 w.Header().Set("X-Robots-Tag","noindex, nofollow")
 w.Header().Set("Content-Security-Policy","default-src 'none'; style-src 'unsafe-inline'; img-src 'self'; frame-ancestors 'none'")
 fail:=func(){http.Error(w,"صفحه در دسترس نیست",500)}
 groups,e:=s.groups();if e!=nil{fail();return}
 var g group
 for _,v:=range groups{if equal(r.PathValue("key"),balebot.PublicID(s.botKey,v.ID)){g=v;break}}
 if g.ID==""||s.botKey==""{http.NotFound(w,r);return}
 k:=r.URL.Query().Get("kind")
 if labels[k]==""{k="juz"}
 tx,e:=s.db.Begin();if e!=nil{fail();return}
 defer tx.Rollback()
 c,e:=current(tx,g.ID);if e!=nil{fail();return}
 a,e:=report(tx,g.ID,c);if e!=nil{fail();return}
 d:=khatmData{Title:g.Title,Intent:balebot.Copy("intent"),Join:balebot.Copy("join"),Mine:balebot.StartURL(g.ID,"mine"),Start:balebot.StartURL(g.ID,"welcome"),Kind:k,Cycle:c,Read:a.Read,Reserved:a.Reserved,Free:total-a.Read-a.Reserved,Completed:a.Completed,Percent:fmt.Sprintf("%.1f",100*float64(a.Read)/total)}
 if e=tx.QueryRow("SELECT count(DISTINCT user_id) FROM claims WHERE group_id=? AND cycle=? AND status IN ('reserved','read')",g.ID,c).Scan(&d.Count);e!=nil{fail();return}
 rows,e:=tx.Query("SELECT number,datetime(completed,'+210 minutes') FROM cycles WHERE group_id=? AND completed IS NOT NULL ORDER BY number DESC LIMIT 10",g.ID)
 if e!=nil{fail();return}
 defer rows.Close()
 for rows.Next(){var n int;var t string;if rows.Scan(&n,&t)!=nil{fail();return};d.History=append(d.History,fmt.Sprintf("دور %d · %s",n,t))}
 if rows.Err()!=nil{fail();return}
 if tx.Commit()!=nil{fail();return}
 var read,reserved [total+1]int
 for _,v:=range a.Entries{for i:=v.Start;i<v.End;i++{if v.Status=="read"{read[i+1]=1}else{reserved[i+1]=1}}}
 for i:=1;i<=total;i++{read[i]+=read[i-1];reserved[i]+=reserved[i-1]}
 for i,z:=range boundaries["page"][1:]{x:=boundaries["page"][i];if read[z]-read[x]==z-x{d.Pages++}}
 opts:=map[int]option{}
 for _,o:=range available(k,a.Entries){opts[o.Number]=o}
 for i,z:=range boundaries[k][1:]{
  x:=boundaries[k][i];n:=i+1
  v:=shareCell{Number:n,State:"mixed",Hint:"ترکیبی"}
  if read[z]-read[x]==z-x{v.State="read";v.Hint="تلاوت شده"}else if reserved[z]-reserved[x]==z-x{v.State="held";v.Hint="رزرو شده"}
  if o,ok:=opts[n];ok{
   if o.Start==x&&o.End==z{v.State="free"}
   v.Hint="انتخاب "+o.Label
   v.Link=balebot.StartURL(g.ID,fmt.Sprintf("%s_%d_%d_%d",k,c,n,o.Start))
  }
  d.Cells=append(d.Cells,v)
 }
 w.Header().Set("Content-Type","text/html; charset=utf-8")
 _=khatmView.Execute(w,d)
}
