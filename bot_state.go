package main

import (
	"encoding/json"
	"net/http"
	"strconv"
)

type dashboardState struct {
	Group, Title, MessageID, Digest string
	Pinned, Daily bool
	Cycle, Read, Reserved, Completed int
}
type botGroup struct { ID,Title string }

func (s *server) botGroups(w http.ResponseWriter,r *http.Request) {
	if !s.authorized(w,r){http.Error(w,"Unauthorized",401);return}
	groups,err:=s.groups()
	if err!=nil{http.Error(w,"Database error",500);return}
	out:=[]botGroup{}
	for _,g:=range groups{out=append(out,botGroup{g.ID,g.Title})}
	jsonOut(w,out)
}
func (s *server) botDashboards(w http.ResponseWriter,r *http.Request) {
	if !s.authorized(w,r){http.Error(w,"Unauthorized",401);return}
	rows,err:=s.db.Query(`SELECT g.id,g.title,COALESCE(s.message_id,''),COALESCE(s.digest,''),COALESCE(s.pinned,0),g.daily,c.number,
		COALESCE(SUM(CASE WHEN a.status='read' THEN a.end-a.start ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN a.status='reserved' THEN a.end-a.start ELSE 0 END),0),
		(SELECT count(*) FROM cycles z WHERE z.group_id=g.id AND z.completed IS NOT NULL)
		FROM groups g JOIN cycles c ON c.group_id=g.id AND c.completed IS NULL
		LEFT JOIN group_bot_state s ON s.group_id=g.id
		LEFT JOIN claims a ON a.group_id=g.id AND a.cycle=c.number AND a.status!='cancelled'
		GROUP BY g.id,c.number ORDER BY g.id`)
	if err!=nil{http.Error(w,"Database error",500);return}
	defer rows.Close()
	out:=[]dashboardState{}
	for rows.Next(){
		var d dashboardState
		if err=rows.Scan(&d.Group,&d.Title,&d.MessageID,&d.Digest,&d.Pinned,&d.Daily,&d.Cycle,&d.Read,&d.Reserved,&d.Completed);err!=nil{http.Error(w,"Database error",500);return}
		out=append(out,d)
	}
	if rows.Err()!=nil{http.Error(w,"Database error",500);return}
	jsonOut(w,out)
}
func (s *server) saveDashboard(w http.ResponseWriter,r *http.Request) {
	if !s.authorized(w,r){http.Error(w,"Unauthorized",401);return}
	var d struct {Group, MessageID, Digest string; Pinned bool}
	if json.NewDecoder(http.MaxBytesReader(w,r.Body,2048)).Decode(&d)!=nil || len(d.Digest)!=64 {
		http.Error(w,"Bad request",400);return
	}
	if _,err:=strconv.ParseInt(d.Group,10,64);err!=nil{http.Error(w,"Bad group",400);return}
	if n,err:=strconv.ParseInt(d.MessageID,10,64);err!=nil||n<=0{http.Error(w,"Bad message",400);return}
	_,err:=s.db.Exec("INSERT INTO group_bot_state(group_id,message_id,digest,pinned) VALUES(?,?,?,?) ON CONFLICT(group_id) DO UPDATE SET message_id=excluded.message_id,digest=excluded.digest,pinned=excluded.pinned",d.Group,d.MessageID,d.Digest,d.Pinned)
	if err!=nil{http.Error(w,"Database error",500);return}
	w.WriteHeader(204)
}
