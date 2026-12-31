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
	// 첫 줄은 세부내용 이름, 아래는 선택지다. 빈 줄 뒤도 선택지다
	got, ok, err := blockRefs(blockGrid("세부2-1\t세부1-1", "w21\tw11", "", "x21", "\ty11"))
	want := "test1/세부1-1=w11,test1/세부1-1=y11,test1/세부1-2=,test2/세부2-1=w21,test2/세부2-1=x21"
	if !ok || err != nil || refText(got) != want {
		t.Fatalf("%v %v %s", ok, err, refText(got))
	}
	// 세부내용에 없는 이름, 이름 없는 열은 칸을 알려 준다
	if _, _, err := blockRefs(blockGrid("없음")); err == nil || !strings.Contains(err.Error(), "A11") {
		t.Fatal(err)
	}
	if _, _, err := blockRefs(blockGrid("세부1-1", "a\tb")); err == nil || !strings.Contains(err.Error(), "B12") {
		t.Fatal(err)
	}
	// 제목 칸은 G열에 있어도 된다
	g := parsePaste("\t\t\t\t\t\t구분\n\t\t\t\t\t\ta\n\t\t\t\t\t\t세부내용\n\t\t\t\t\t\ta\n\t\t\t\t\t\td\n\t\t\t\t\t\t작업내용\n\t\t\t\t\t\td\n\t\t\t\t\t\tw")
	got, _, err = blockRefs(g)
	if err != nil || refText(got) != "a/d=w" {
		t.Fatalf("%v %s", err, refText(got))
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
