package balebot

import (
 "strings"
 "time"
)

// Three image changes per day; alternate communal reading, lanterns and shrine artwork.
// On a named commemoration use the associated site in the afternoon.
func devotionalArt(o occasion,now time.Time) string {
 t:=now.In(time.FixedZone("Tehran",12600))
 slot:=0
 if t.Hour()>=22||t.Hour()<6{slot=2}else if t.Hour()>=14{slot=1}
 sites:=[]string{"najaf","karbala","mashhad","kazimayn","samarra","baqi"}
 site:=sites[(t.YearDay()-1)%len(sites)]
 for _,m:=range []struct{key,site string}{
 {"امام حسن عسکری","samarra"},{"امام هادی","samarra"},{"امام علی النقی","samarra"},
 {"امام رضا","mashhad"},{"امام جواد","kazimayn"},{"امام محمد تقی","kazimayn"},{"امام موسی کاظم","kazimayn"},
 {"امام حسین","karbala"},{"سیدالشهدا","karbala"},{"ابوالفضل","karbala"},
 {"امیرالمؤمنین","najaf"},{"امیرالمومنین","najaf"},
 {"امام حسن مجتبی","baqi"},{"امام سجاد","baqi"},{"امام زین‌العابدین","baqi"},{"امام محمد باقر","baqi"},{"امام جعفر صادق","baqi"},
 }{if strings.Contains(o.message,m.key){site=m.site;break}}
 switch slot{
 case 0:return "devotional_circle"
 case 1:return "devotional_"+site
 default:return "devotional_lantern"
 }
}
