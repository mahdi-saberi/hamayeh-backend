package main

import (
 "fmt"
 "html/template"
 "net/http"
 "sort"
 "strconv"
 _ "embed"
)

//go:embed reader.html
var readerHTML string

type readerPage struct {
 Page, Start, End int
 Label string
 Partial bool
}
func readerPages(start,end int) []readerPage {
 if start<0||end>total||start>=end{return nil}
 b:=boundaries["page"]
 out:=[]readerPage{}
 for i:=1;i<len(b);i++ {
  a,z:=max(start,b[i-1]),min(end,b[i])
  if a<z {out=append(out,readerPage{i,a,z,label("page",i,a,z),a!=b[i-1]||z!=b[i]})}
 }
 return out
}
func ayahURL(i int) string {
 b:=boundaries["sura"]
 sura:=sort.Search(len(b),func(j int)bool{return b[j]>i})-1
 return fmt.Sprintf("https://cdn.myquran.com/audio/ayah/%03d%03d.mp3",sura+1,i-b[sura]+1)
}
var readerTemplate=template.Must(template.New("reader").Parse(readerHTML))
func readerWeb(w http.ResponseWriter,r *http.Request) {
 p,e:=strconv.Atoi(r.URL.Query().Get("page"))
 if e!=nil||p<1||p>604 {http.Error(w,"Invalid page",400);return}
 b:=boundaries["page"]
 a,z:=b[p-1],b[p]
 if v:=r.URL.Query().Get("start");v!="" {a,e=strconv.Atoi(v);if e!=nil{http.Error(w,"Invalid start",400);return}}
 if v:=r.URL.Query().Get("end");v!="" {z,e=strconv.Atoi(v);if e!=nil{http.Error(w,"Invalid end",400);return}}
 if a<b[p-1]||z>b[p]||a>=z {http.Error(w,"Invalid range",400);return}
 d:=struct{Page int;Label,Image string;Partial bool;Audio []string}{
  p,label("page",p,a,z),fmt.Sprintf("https://cdn.myquran.com/img/page/%d.png",p),a!=b[p-1]||z!=b[p],nil,
 }
 if !d.Partial{d.Audio=[]string{fmt.Sprintf("https://cdn.myquran.com/audio/page/%d.mp3",p)}}else{for i:=a;i<z;i++{d.Audio=append(d.Audio,ayahURL(i))}}
 w.Header().Set("Content-Type","text/html; charset=utf-8")
 w.Header().Set("Referrer-Policy","no-referrer")
 w.Header().Set("Content-Security-Policy","default-src 'none'; img-src https://cdn.myquran.com; media-src https://cdn.myquran.com; style-src 'unsafe-inline'; script-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'")
 if e:=readerTemplate.Execute(w,d);e!=nil{return}
}
