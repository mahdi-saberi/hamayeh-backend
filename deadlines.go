package main

import (
 "context"
 "database/sql"
 "fmt"
 "log"
 "time"
 "hamayeh/backend/internal/persiantime"
)

// Existing active reservations get a full default period from migration,
// not a retroactive expiry based on their original creation date.
func initializeDeadlines(db *sql.DB,now int64) error {
 _,err:=db.Exec(`INSERT OR IGNORE INTO claim_deadlines(claim_id,expires_at,duration_hours)
 SELECT a.id,?+3600*CASE a.kind WHEN 'juz' THEN COALESCE(d.juz_hours,168) WHEN 'hizb' THEN COALESCE(d.hizb_hours,72) ELSE COALESCE(d.page_hours,24) END,
 CASE a.kind WHEN 'juz' THEN COALESCE(d.juz_hours,168) WHEN 'hizb' THEN COALESCE(d.hizb_hours,72) ELSE COALESCE(d.page_hours,24) END
 FROM claims a LEFT JOIN group_deadlines d ON d.group_id=a.group_id WHERE a.status='reserved'`,now)
 return err
}
func deadlineHours(tx *sql.Tx,group,kind string)(int,error){
 var h int
 err:=tx.QueryRow(`SELECT CASE ? WHEN 'juz' THEN COALESCE(d.juz_hours,168) WHEN 'hizb' THEN COALESCE(d.hizb_hours,72) ELSE COALESCE(d.page_hours,24) END FROM groups g LEFT JOIN group_deadlines d ON d.group_id=g.id WHERE g.id=?`,kind,group).Scan(&h)
 return h,err
}
type dueClaim struct {
 id,number,start,end int
 group,user,name,kind,title string
 deadline int64
 reminder,notify,extended bool
}
func sweepDeadlines(tx *sql.Tx,now int64)error{
 rows,err:=tx.Query(`SELECT a.id,a.group_id,a.user_id,a.name,a.kind,a.number,a.start,a.end,g.title,d.expires_at,d.reminded,COALESCE(s.notify_cancel,0),d.extended
 FROM claim_deadlines d JOIN claims a ON a.id=d.claim_id JOIN groups g ON g.id=a.group_id LEFT JOIN group_bot_state s ON s.group_id=g.id
 WHERE a.status='reserved' AND d.expires_at<=? AND (d.expires_at<=? OR d.reminded=0)`,now+3600,now)
 if err!=nil{return err}
 var due []dueClaim
 for rows.Next(){var v dueClaim;if err=rows.Scan(&v.id,&v.group,&v.user,&v.name,&v.kind,&v.number,&v.start,&v.end,&v.title,&v.deadline,&v.reminder,&v.notify,&v.extended);err!=nil{rows.Close();return err};due=append(due,v)}
 err=rows.Err();rows.Close();if err!=nil{return err}
 for _,v:=range due{
  name:=announcementLabel(v.kind,v.number,v.start,v.end)
  if v.deadline<=now{
   if _,err=tx.Exec("UPDATE claims SET status='cancelled',read_at=NULL WHERE id=? AND status='reserved'",v.id);err!=nil{return err}
   if v.notify{if _,err=tx.Exec("INSERT INTO outbox(group_id,message) VALUES(?,?)",v.group,fmt.Sprintf("⏳ مهلت رزرو %s برای %s تمام شد؛ محدوده آزاد است.",name,v.name));err!=nil{return err}}
   continue
  }
  if v.reminder{continue}
  msg:=fmt.Sprintf("⏳ یادآوری هم‌تلاوت | %s\nتا %s برای ثبت تلاوت %s فرصت دارید. اگر تلاوت را ثبت نکنید، محدوده خودکار آزاد می‌شود.",v.title,persiantime.Format(v.deadline),name)
  if !v.extended{msg+=" در صورت نیاز، از «رزروهای من» یک بار مهلت را تمدید کنید."}
  res,e:=tx.Exec("INSERT INTO outbox(group_id,message) VALUES(?,?)",v.group,msg);if e!=nil{return e}
  id,e:=res.LastInsertId();if e!=nil{return e}
  if _,e=tx.Exec("INSERT INTO outbox_private(id,claim_id,user_id,expires_at) VALUES(?,?,?,?)",id,v.id,v.user,v.deadline);e!=nil{return e}
  if _,e=tx.Exec("UPDATE claim_deadlines SET reminded=1 WHERE claim_id=?",v.id);e!=nil{return e}
 }
 // Drop expired, completed, cancelled or superseded reminder jobs.
 _,err=tx.Exec(`DELETE FROM outbox WHERE id IN (SELECT p.id FROM outbox_private p JOIN claims a ON a.id=p.claim_id JOIN claim_deadlines d ON d.claim_id=a.id WHERE a.status!='reserved' OR p.expires_at!=d.expires_at OR p.expires_at<=?)`,now)
 return err
}
func (s *server) deadlineLoop(ctx context.Context){
 ticker:=time.NewTicker(30*time.Second);defer ticker.Stop()
 for {
  tx,err:=s.db.BeginTx(ctx,nil)
  if err==nil{err=sweepDeadlines(tx,time.Now().Unix());if err==nil{err=tx.Commit()};_ = tx.Rollback()}
  if err!=nil&&ctx.Err()==nil{log.Printf("deadlines: %v",err)}
  select{case <-ctx.Done():return;case <-ticker.C:}
 }
}
func (v entry) DeadlineText() string{
 if v.Status!="reserved"||v.ExpiresAt<=0{return "—"}
 minutes:=(v.ExpiresAt-time.Now().Unix()+59)/60
 if minutes<=0{return "منقضی"}
 var s string
 if minutes>=1440{s=fmt.Sprintf("%d روز و %d ساعت",minutes/1440,(minutes%1440)/60)}else if minutes>=60{s=fmt.Sprintf("%d ساعت و %d دقیقه",minutes/60,minutes%60)}else{s=fmt.Sprintf("%d دقیقه",minutes)}
 if v.Extended{s+=" (تمدید شده)"}
 return persiantime.Format(v.ExpiresAt)+" — "+s
}
