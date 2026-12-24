package balebot

import (
 "crypto/hmac"
 "crypto/sha256"
 "encoding/base64"
 "encoding/json"
 "strings"
 "strconv"
)

func PublicID(key,group string) string {
 h:=hmac.New(sha256.New,[]byte(key))
 h.Write([]byte("khatm/v1/"+group))
 return base64.RawURLEncoding.EncodeToString(h.Sum(nil)[:18])
}
func PublicURL(key,group string) string {
 return strings.TrimRight(env("PUBLIC_BASE_URL","https://hamtalavat.darkube.ir"),"/")+"/k/"+PublicID(key,group)
}
func StartURL(group,action string) string {
 return "https://ble.ir/"+strings.TrimPrefix(env("BALE_BOT_USERNAME","hamtalavat_bot"),"@")+"?start="+group+"_"+action
}
// Links only navigate to a preview. Membership and explicit confirmation are still required.
func startAction(payload string) string {
 p:=strings.Split(payload,"_")
 if len(p)>=2 && len(payload)<=64 {
  if _,err:=strconv.ParseInt(p[0],10,64);err==nil {
   prefix:="g:"+p[0]+":"
   if len(p)==2 && (p[1]=="mine"||p[1]=="welcome"){return prefix+p[1]}
   if len(p)==5 && labels[p[1]]!="" {
    for _,v:=range p[2:] {if _,err:=strconv.ParseUint(v,10,31);err!=nil{return "welcome"}}
    return prefix+"preview:"+strings.Join(p[1:],":")
   }
  }
 }
 return "welcome"
}
func (v Button) MarshalJSON() ([]byte,error) {
 if strings.HasPrefix(v.Data,"https://") {
  return json.Marshal(map[string]string{"text":v.Text,"url":v.Data})
 }
 type plain Button
 return json.Marshal(plain(v))
}
