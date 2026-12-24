package balebot
import "testing"
func TestStartOnlyPreviews(t *testing.T){
 if startAction("-123_page_4_2_7")!="g:-123:preview:page:4:2:7"{t.Fatal("bad preview")}
 for _,p:=range []string{"-123_read_1","-123_reserve_4_2_7","-123_page_4_2_x"}{
  if startAction(p)!="welcome"{t.Fatal(p)}
 }
}
