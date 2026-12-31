package main

import (
	"strings"
	"testing"
)

func blockGrid(work ...string) [][]string {
	text := "구분\t\t\ntest1\ntest2\n\n세부내용\ntest1\ttest2\n세부1-1\t세부2-1\n세부1-2\t\n\t\n작업내용\n" + strings.Join(work, "\n")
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
	// 열은 구분, 줄은 세부내용 순번. 빈 줄 뒤 덩어리도 같은 배치다
	got, ok, err := blockRefs(blockGrid("w11\tw21", "w12", "", "x11\tx21", "", "", "\ty21"))
	want := "test1/세부1-1=w11,test1/세부1-1=x11,test1/세부1-2=w12,test2/세부2-1=w21,test2/세부2-1=x21,test2/세부2-1=y21"
	if !ok || err != nil || refText(got) != want {
		t.Fatalf("%v %v %s", ok, err, refText(got))
	}
	// 작업내용이 없는 세부내용도 남는다
	got, _, err = blockRefs(blockGrid("a"))
	want = "test1/세부1-1=a,test1/세부1-2=,test2/세부2-1="
	if err != nil || refText(got) != want {
		t.Fatalf("%v %s", err, refText(got))
	}
	// 맞는 세부내용이 없는 칸은 어느 칸인지 알려 준다
	if _, ok, err := blockRefs(blockGrid("a\tb", "c\td")); !ok || err == nil || !strings.Contains(err.Error(), "B12") {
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
