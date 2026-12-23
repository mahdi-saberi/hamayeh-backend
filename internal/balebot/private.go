package balebot

import (
	"context"
	"fmt"
	"strings"
	"strconv"
	"time"
)

type botGroup struct { ID,Title string }

func (b *Bot) isMember(ctx context.Context, group,user string) bool {
	ctx,cancel:=context.WithTimeout(ctx,6*time.Second)
	defer cancel()
	var result struct { Status string; IsMember bool `json:"is_member"` }
	if err:=b.call(ctx,"getChatMember",map[string]string{"chat_id":group,"user_id":user},&result);err!=nil {return false}
	switch strings.ToLower(result.Status) {
	case "creator","owner","administrator","member": return true
	case "restricted": return result.IsMember
	default: return false
	}
}

// Scope every action to its original group, so old menus cannot mutate a new group.
func scopeButtons(group string,buttons [][]Button) [][]Button {
	out:=make([][]Button,0,len(buttons)+1)
	for _,row:=range buttons {
		var rr []Button
		for _,button:=range row {
			button.Data="g:"+group+":"+button.Data
			rr=append(rr,button)
		}
		out=append(out,rr)
	}
	return append(out,[]Button{{"تغییر گروه","groups"}})
}

// Re-verify live membership before exposing group names or every group-scoped action.
func (b *Bot) resolveGroup(ctx context.Context, chat,user,data string)(botGroup,string,bool,error) {
	var groups []botGroup
	if err:=b.backend(ctx,"GET","/api/groups",nil,&groups);err!=nil{return botGroup{},"",true,err}
	if strings.HasPrefix(data,"g:") {
		p:=strings.SplitN(data,":",3)
		if len(p)==3 {
			if _,err:=strconv.ParseInt(p[1],10,64);err==nil {
				for _,g:=range groups {
					if g.ID==p[1] && b.isMember(ctx,g.ID,user) {
						return g,p[2],false,nil
					}
				}
			}
		}
		return botGroup{},"",true,b.send(ctx,chat,"دسترسی به این گروه تأیید نشد. اگر عضو هستید، از مدیر بخواهید دسترسی بازو را بررسی کند.",[][]Button{{{"انتخاب گروه","groups"}}})
	}
	switch data {
	case "welcome","menu","status","mine","groups":
	default:
		return botGroup{},"",true,b.send(ctx,chat,"منوی قبلی منقضی شده است. دوباره گروه خود را انتخاب کنید.",[][]Button{{{"انتخاب گروه","groups"}}})
	}
	var allowed []botGroup
	for _,g:=range groups {if b.isMember(ctx,g.ID,user){allowed=append(allowed,g)}}
	if len(allowed)==1 && data!="groups" {return allowed[0],data,false,nil}
	if len(allowed)==0 {
		theme:=themeFor(time.Now())
		text:="🌿 به هم‌تلاوت خوش آمدید!\n\nعضویت شما در هیچ گروه فعال تأیید نشده است. اگر عضو گروه هستید، از مدیر بخواهید بازو را مدیر گروه کند و دسترسی بررسی اعضا را فعال کند."
		return botGroup{},"",true,b.sendWithArt(ctx,chat,theme.message+"\n\n"+text,[][]Button{{{"بررسی دوباره","groups"}}},theme.art)
	}
	action:=data
	if action=="groups" {action="menu"}
	var buttons [][]Button
	for _,g:=range allowed {buttons=append(buttons,[]Button{{g.Title,fmt.Sprintf("g:%s:%s",g.ID,action)}})}
	return botGroup{},"",true,b.send(ctx,chat,"گروه ختم موردنظر را انتخاب کنید.",buttons)
}
