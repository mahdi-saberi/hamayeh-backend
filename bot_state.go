package main

import (
	"encoding/json"
 "database/sql"
 "errors"
	"net/http"
	"strconv"
)

type dashboardState struct {
	Group, Title, MessageID, Digest, ArtKey, OldMessageID string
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
	rows,err:=s.db.Query(`SELECT g.id,g.title,COALESCE(s.message_id,''),COALESCE(s.digest,''),COALESCE(s.pinned,0),g.daily,c.number,COALESCE(m.art_key,''),COALESCE(m.old_message_id,''),
		COALESCE(SUM(CASE WHEN a.status='read' THEN a.end-a.start ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN a.status='reserved' THEN a.end-a.start ELSE 0 END),0),
		(SELECT count(*) FROM cycles z WHERE z.group_id=g.id AND z.completed IS NOT NULL)
		FROM groups g JOIN cycles c ON c.group_id=g.id AND c.completed IS NULL
		LEFT JOIN group_bot_state s ON s.group_id=g.id
		LEFT JOIN group_dashboard_media m ON m.group_id=g.id
		LEFT JOIN claims a ON a.group_id=g.id AND a.cycle=c.number AND a.status!='cancelled'
		GROUP BY g.id,c.number ORDER BY g.id`)
	if err!=nil{http.Error(w,"Database error",500);return}
	defer rows.Close()
	out:=[]dashboardState{}
	for rows.Next(){
		var d dashboardState
		if err=rows.Scan(&d.Group,&d.Title,&d.MessageID,&d.Digest,&d.Pinned,&d.Daily,&d.Cycle,&d.ArtKey,&d.OldMessageID,&d.Read,&d.Reserved,&d.Completed);err!=nil{http.Error(w,"Database error",500);return}
		out=append(out,d)
	}
	if rows.Err()!=nil{http.Error(w,"Database error",500);return}
	jsonOut(w,out)
}
func (s *server) saveDashboard(w http.ResponseWriter,r *http.Request) {
	if !s.authorized(w,r){http.Error(w,"Unauthorized",401);return}
	var d struct {Group, MessageID, Digest, ArtKey, OldMessageID string; Pinned bool}
	if json.NewDecoder(http.MaxBytesReader(w,r.Body,2048)).Decode(&d)!=nil || len(d.Digest)!=64 {
		http.Error(w,"Bad request",400);return
	}
	if _,err:=strconv.ParseInt(d.Group,10,64);err!=nil{http.Error(w,"Bad group",400);return}
	if n,err:=strconv.ParseInt(d.MessageID,10,64);err!=nil||n<=0{http.Error(w,"Bad message",400);return}
	if d.OldMessageID!="" {if n,err:=strconv.ParseInt(d.OldMessageID,10,64);err!=nil||n<=0||d.OldMessageID==d.MessageID {http.Error(w,"Bad previous message",400);return}}
	if len(d.ArtKey)>64 {http.Error(w,"Bad art",400);return}
	tx,err:=s.db.Begin()
	if err!=nil{http.Error(w,"Database error",500);return}
	defer tx.Rollback()
	var groupID string
	if err=tx.QueryRow("SELECT id FROM groups WHERE id=?",d.Group).Scan(&groupID);errors.Is(err,sql.ErrNoRows){
		// Handle a dashboard photo sent just as its group was deleted.
		if err=queueDashboardCleanup(tx,d.Group,d.MessageID,d.OldMessageID);err==nil{err=tx.Commit()}
		if err!=nil{http.Error(w,"Database error",500);return}
		http.Error(w,"Group removed",410);return
	}else if err!=nil{http.Error(w,"Database error",500);return}
	_,err=tx.Exec("INSERT INTO group_bot_state(group_id,message_id,digest,pinned,notify_reserve,notify_read) VALUES(?,?,?,?,0,0) ON CONFLICT(group_id) DO UPDATE SET message_id=excluded.message_id,digest=excluded.digest,pinned=excluded.pinned",d.Group,d.MessageID,d.Digest,d.Pinned)
	if err==nil {_,err=tx.Exec("INSERT INTO group_dashboard_media(group_id,art_key,old_message_id) VALUES(?,?,?) ON CONFLICT(group_id) DO UPDATE SET art_key=excluded.art_key,old_message_id=excluded.old_message_id",d.Group,d.ArtKey,d.OldMessageID)}
	if err==nil {err=tx.Commit()}
	if err!=nil{http.Error(w,"Database error",500);return}
	w.WriteHeader(204)
}
