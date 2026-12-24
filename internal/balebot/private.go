package balebot

import (
	"context"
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
	out:=make([][]Button,0,len(buttons))
	for _,row:=range buttons {
		var rr []Button
		for _,button:=range row {
			button.Data="g:"+group+":"+button.Data
			rr=append(rr,button)
		}
		out=append(out,rr)
	}
	return out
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
						b.rememberGroup(user,g.ID)
                        if p[2]=="groups"{p[2]="menu"}
                        return g,p[2],false,nil
					}
				}
			}
		}
		return botGroup{},"",true,b.send(ctx,chat,Copy("access"),nil)
	}
	switch data {
	case "welcome","menu","status","mine","groups":
	default:
		return botGroup{},"",true,b.send(ctx,chat,Copy("choose"),nil)
	}
	var allowed []botGroup
	for _,g:=range groups {if b.isMember(ctx,g.ID,user){allowed=append(allowed,g)}}
	if data=="groups"{data="menu"}
    if len(allowed)==1 {b.rememberGroup(user,allowed[0].ID);return allowed[0],data,false,nil}
    b.activeGroupMu.Lock()
    remembered:=b.activeGroups[user]
    b.activeGroupMu.Unlock()
    for _,g:=range allowed{if g.ID==remembered{return g,data,false,nil}}
	if len(allowed)==0 {
		theme:=themeFor(time.Now())
		text:=Copy("welcome")+"\n\n"+Copy("missing")
		return botGroup{},"",true,b.sendWithArt(ctx,chat,theme.message+"\n\n"+text,[][]Button{{{"بررسی دوباره","welcome"}}},devotionalArt(theme,time.Now()))
	}
	return botGroup{},"",true,b.send(ctx,chat,Copy("choose"),nil)
}

func(b *Bot) rememberGroup(user,group string){
 b.activeGroupMu.Lock()
 defer b.activeGroupMu.Unlock()
 if b.activeGroups==nil{b.activeGroups=make(map[string]string)}
 b.activeGroups[user]=group
}
