package main

import (
	"strings"
	"testing"
)

func blockGrid(work ...string) [][]string {
	text := "구분\t\t\ntest1\ntest2\ntest3\n\n세부내용\ntest1\ttest2\n세부1-1\t세부2-1\n세부1-2\t\n\t\n작업내용\n" + strings.Join(work, "\n")
	return parsePaste(text)
}

func refText(rows []RefRow) string {
	var s []string
	for _, r := range rows {
		s = append(s, r.Gubun+"/"+r.Detail+"="+r.Template)
	}
	return strings.Join(s, ",")
}

func TestBlockRefs(t *testing.T) {
	// 열 순서로 짝짓기: 세부1-1, 세부1-2, 세부2-1. 빈 줄 뒤도 작업내용이다
	got, ok, err := blockRefs(blockGrid("w11\tw12\tw21", "x11", "", "y11\t\ty21"))
	want := "test1/세부1-1=w11,test1/세부1-1=x11,test1/세부1-1=y11,test1/세부1-2=w12,test2/세부2-1=w21,test2/세부2-1=y21"
	if !ok || err != nil || refText(got) != want {
		t.Fatalf("%v %v %s", ok, err, refText(got))
	}
	// 첫 줄이 세부내용 이름이면 제목으로 쓴다. 작업내용이 없는 세부내용도 남는다
	got, _, err = blockRefs(blockGrid("세부2-1\t세부1-1", "a\tb"))
	want = "test1/세부1-1=b,test1/세부1-2=,test2/세부2-1=a"
	if err != nil || refText(got) != want {
		t.Fatalf("%v %s", err, refText(got))
	}
	if _, ok, err := blockRefs(blockGrid("a\tb\tc\td")); !ok || err == nil || !strings.Contains(err.Error(), "D열") {
		t.Fatal(err)
	}
	// 제목 줄이 덜 갖춰지면 알려 준다
	if _, ok, err := blockRefs(parsePaste("구분\na\n세부내용\tx\n작업내용\nw")); !ok || err == nil || !strings.Contains(err.Error(), "세부내용") {
		t.Fatal(ok, err)
	}
	// 기존 양식(제목 한 줄에 구분, 세부내용, 작업내용)은 블록이 아니다
	if _, ok, _ := blockRefs([][]string{{"구분", "세부내용", "작업내용"}, {"a", "b", "c"}}); ok {
		t.Fatal("기존 양식을 블록으로 읽음")
	}
}
