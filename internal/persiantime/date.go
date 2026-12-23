// Package persiantime formats contemporary Iranian civil dates in Tehran time.
package persiantime

import (
 "fmt"
 "strings"
 "time"
)
var tehran=time.FixedZone("Tehran",3*3600+30*60)
var weekdays=[7]string{"یکشنبه","دوشنبه","سه‌شنبه","چهارشنبه","پنجشنبه","جمعه","شنبه"}
var months=[12]string{"فروردین","اردیبهشت","خرداد","تیر","مرداد","شهریور","مهر","آبان","آذر","دی","بهمن","اسفند"}
var digits=strings.NewReplacer("0","۰","1","۱","2","۲","3","۳","4","۴","5","۵","6","۶","7","۷","8","۸","9","۹")
// Contemporary Gregorian-to-Solar Hijri conversion using integer day counts.
func jalali(gy,gm,gd int)(int,int,int){
 offsets:=[12]int{0,31,59,90,120,151,181,212,243,273,304,334}
 gy2:=gy;if gm>2{gy2++}
 days:=355666+365*gy+(gy2+3)/4-(gy2+99)/100+(gy2+399)/400+gd+offsets[gm-1]
 jy:=-1595+33*(days/12053);days%=12053
 jy+=4*(days/1461);days%=1461
 if days>365{jy+=(days-1)/365;days=(days-1)%365}
 if days<186{return jy,1+days/31,1+days%31}
 return jy,7+(days-186)/30,1+(days-186)%30
}
// Format converts a Unix deadline to a Persian weekday, date and precise local time.
func Format(unix int64)string{
 t:=time.Unix(unix,0).In(tehran)
 y,m,d:=jalali(t.Year(),int(t.Month()),t.Day())
 return digits.Replace(fmt.Sprintf("%s %d %s %d، ساعت %02d:%02d (به وقت ایران)",weekdays[t.Weekday()],d,months[m-1],y,t.Hour(),t.Minute()))
}
