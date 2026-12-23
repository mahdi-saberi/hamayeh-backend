package persiantime

import (
 "testing"
 "time"
)
func TestFormat(t *testing.T){
 for _,c:=range []struct{utc time.Time;want string}{
  {time.Date(2026,12,23,19,30,0,0,time.UTC),"چهارشنبه ۲ دی ۱۴۰۵، ساعت ۲۳:۰۰ (به وقت ایران)"},
  {time.Date(2026,12,28,19,30,0,0,time.UTC),"دوشنبه ۷ دی ۱۴۰۵، ساعت ۲۳:۰۰ (به وقت ایران)"},
  {time.Date(2026,3,20,20,30,0,0,time.UTC),"شنبه ۱ فروردین ۱۴۰۵، ساعت ۰۰:۰۰ (به وقت ایران)"},
 }{if got:=Format(c.utc.Unix());got!=c.want{t.Errorf("got %q want %q",got,c.want)}}
}
