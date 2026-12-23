package balebot

import (
	"os"
	"strconv"
	"time"
)

type occasion struct { art, message string }

var everyday = occasion{"welcome","هر آیه، سهمی از یک ختم جمعی؛ با هم قرآن می‌خوانیم."}
var ramadanTheme = occasion{"ramadan","🌙 ماه مبارک رمضان؛ فرصتی برای انس بیشتر با قرآن. طاعات و عبادات قبول."}
var muharramTheme = occasion{"mourning","ایام عزاداری محرم؛ ثواب تلاوتمان را به سیدالشهدا (ع) هدیه می‌کنیم."}

// Common Twelver Shi'a commemorations, using the dates commonly observed in Iran.
// Lunar month starts are approximated by the civil Islamic calendar; operator may adjust for sighting.
var occasions = map[[2]int]occasion{
	{1,9}: {"mourning","تاسوعای حسینی؛ یاد و نام حضرت ابوالفضل (ع) گرامی باد."},
	{1,10}: {"mourning","عاشورای حسینی؛ یاد امام حسین (ع) و یارانش گرامی باد."},
	{1,25}: {"mourning","سالروز شهادت امام سجاد (ع) تسلیت باد."},
	{2,20}: {"mourning","اربعین حسینی؛ یاد سیدالشهدا (ع) گرامی باد."},
	{2,28}: {"mourning","رحلت پیامبر اکرم (ص) و شهادت امام حسن مجتبی (ع) تسلیت باد."},
	{3,8}: {"mourning","شهادت امام حسن عسکری (ع) تسلیت باد."},
	{3,9}: {"celebration","✨ سالروز آغاز امامت حضرت ولی‌عصر (عج) مبارک باد."},
	{3,17}: {"celebration","✨ میلاد پیامبر اکرم (ص) و امام جعفر صادق (ع) مبارک باد."},
	{4,8}: {"celebration","✨ میلاد امام حسن عسکری (ع) مبارک باد."},
	{4,10}: {"mourning","وفات حضرت فاطمه معصومه (س) تسلیت باد."},
	{5,5}: {"celebration","✨ میلاد حضرت زینب (س) مبارک باد."},
	{5,13}: {"mourning","ایام فاطمیه؛ شهادت حضرت زهرا (س) به روایتی تسلیت باد."},
	{6,3}: {"mourning","سالروز شهادت حضرت فاطمه زهرا (س) تسلیت باد."},
	{6,20}: {"celebration","✨ میلاد حضرت فاطمه زهرا (س) مبارک باد."},
	{7,1}: {"celebration","✨ میلاد امام محمد باقر (ع) و آغاز ماه رجب مبارک باد."},
	{7,3}: {"mourning","شهادت امام علی النقی (ع) تسلیت باد."},
	{7,10}: {"celebration","✨ میلاد امام محمد تقی (ع) مبارک باد."},
	{7,13}: {"celebration","✨ میلاد امیرالمؤمنین علی (ع) مبارک باد."},
	{7,15}: {"mourning","سالروز وفات حضرت زینب (س) تسلیت باد."},
	{7,25}: {"mourning","شهادت امام موسی کاظم (ع) تسلیت باد."},
	{7,27}: {"celebration","✨ عید مبعث پیامبر اکرم (ص) مبارک باد."},
	{8,3}: {"celebration","✨ میلاد امام حسین (ع) مبارک باد."},
	{8,4}: {"celebration","✨ میلاد حضرت ابوالفضل عباس (ع) مبارک باد."},
	{8,5}: {"celebration","✨ میلاد امام زین‌العابدین (ع) مبارک باد."},
	{8,11}: {"celebration","✨ میلاد حضرت علی‌اکبر (ع) مبارک باد."},
	{8,15}: {"celebration","✨ نیمه شعبان؛ میلاد حضرت مهدی (عج) مبارک باد."},
	{9,15}: {"celebration","✨ میلاد امام حسن مجتبی (ع) مبارک باد."},
	{9,19}: {"mourning","ایام قدر و ضربت خوردن امیرالمؤمنین (ع)؛ التماس دعا."},
	{9,21}: {"mourning","شهادت امیرالمؤمنین علی (ع) تسلیت باد."},
	{9,23}: {"ramadan","🌙 شب‌های قدر؛ به یاد یکدیگر دعا کنیم."},
	{10,1}: {"celebration","✨ عید سعید فطر مبارک باد."},
	{10,25}: {"mourning","شهادت امام جعفر صادق (ع) تسلیت باد."},
	{11,1}: {"celebration","✨ میلاد حضرت معصومه (س) و آغاز دهه کرامت مبارک باد."},
	{11,11}: {"celebration","✨ میلاد امام رضا (ع) مبارک باد."},
	{12,7}: {"mourning","شهادت امام محمد باقر (ع) تسلیت باد."},
	{12,9}: {"ramadan","🌙 روز عرفه؛ روز دعا و نیایش."},
	{12,10}: {"celebration","✨ عید سعید قربان مبارک باد."},
	{12,15}: {"celebration","✨ میلاد امام هادی (ع) مبارک باد."},
	{12,18}: {"celebration","✨ عید سعید غدیر خم مبارک باد."},
	{12,20}: {"celebration","✨ میلاد امام موسی کاظم (ع) مبارک باد."},
	{12,24}: {"celebration","✨ روز مباهله گرامی باد."},
}

// Gregorian civil day number, with a noon-based integer epoch.
func gregorianJDN(y,m,d int) int {
	a := (14-m)/12
	y += 4800-a
	m += 12*a-3
	return d+(153*m+2)/5+365*y+y/4-y/100+y/400-32045
}
func islamicJDN(y,m,d int) int {
	return 1948440+354*(y-1)+(3+11*y)/30+(59*(m-1)+1)/2+d-1
}
func hijriDate(now time.Time, offset int) (year,month,day int) {
	t := now.In(time.FixedZone("Tehran",12600)).AddDate(0,0,offset)
	y,m,d := t.Date()
	j := gregorianJDN(y,int(m),d)
	year = (30*(j-1948440)+10646)/10631
	for islamicJDN(year+1,1,1) <= j { year++ }
	for islamicJDN(year,1,1) > j { year-- }
	month = 1
	for month < 12 && islamicJDN(year,month+1,1) <= j { month++ }
	day = j-islamicJDN(year,month,1)+1
	return
}
func occasionForDate(now time.Time, offset int) occasion {
	_,m,d := hijriDate(now,offset)
	key := [2]int{m,d}
	_,tomorrow,_ := hijriDate(now.AddDate(0,0,1),offset)
	if m==2 && tomorrow==3 { return occasion{"mourning","شهادت امام رضا (ع) تسلیت باد."} }
	if m==11 && tomorrow==12 { return occasion{"mourning","شهادت امام جواد (ع) تسلیت باد."} }
	if m==5 && tomorrow==6 { return occasion{"heritage","یاد محمد بن عثمان، دومین نایب خاص امام عصر (عج)، در آخر جمادی‌الاول."} }
	if o,ok := occasions[key]; ok {
		if h,found := historicalOccasions[key]; found { o.message += "\n" + h.message }
		if m==7 && d==13 { o.message += "\nآغاز ایام‌البیض و روزهای اعتکاف." }
		if m==12 && d==9 { o.message += "\nیاد مسلم بن عقیل و هانی بن عروه." }
		return o
	}
	if o,ok := historicalOccasions[key]; ok {
		if m==1 && d<=10 { o.art="mourning" }
		if m==9 && o.art=="heritage" { o.art="ramadan" }
		return o
	}
	p := dailyReflection(m,d)
	switch {
	case m==1 && d<=10: p.art=muharramTheme.art; p.message=muharramTheme.message+"\n"+p.message
	case m==9: p.art=ramadanTheme.art; p.message=ramadanTheme.message+"\n"+p.message
	case m==11 && d<=11: p.art="heritage"; p.message="دهه کرامت؛ فرصت یاد اهل‌بیت (ع).\n"+p.message
	case m==12 && d>=11 && d<=13: p.art="heritage"; p.message="ایام تشریق؛ فرصتی برای یاد خدا.\n"+p.message
	}
	return p
}
func themeFor(now time.Time) occasion {
	offset,_ := strconv.Atoi(os.Getenv("HIJRI_DAY_OFFSET"))
	if offset < -2 || offset > 2 { offset=0 }
	return occasionForDate(now,offset)
}
