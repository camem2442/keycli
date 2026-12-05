package opcsv

import (
	"os"
	"strings"
	"testing"
)

func TestParseHeaderAliasesAndRows(t *testing.T) {
	csv := "\xEF\xBB\xBFTitle,Website,Username,Password,One-Time Password,Favourite,Archived,Tags,Notes\r\n" +
		"GitHub,https://github.com/login,octocat,synthetic,otpauth://totp/GitHub:octocat?secret=JBSWY3DPEHPK3PXP,true,false,work,\"line one\nline two\"\r\n" +
		"Old,https://old.example,old,synthetic2,,false,true,old,\r\n"
	rows, err := Parse(strings.NewReader(csv))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	if rows[0].Title != "GitHub" || rows[0].URL != "https://github.com/login" ||
		rows[0].Username != "octocat" || rows[0].Password != "synthetic" ||
		rows[0].OTP == "" || rows[0].Archived || rows[0].Tags != "work" ||
		rows[0].Notes != "line one\nline two" {
		t.Fatalf("row = %+v", rows[0])
	}
	if !rows[1].Archived {
		t.Fatalf("archived row not detected: %+v", rows[1])
	}
}

func TestParseRequiresTitleAndPassword(t *testing.T) {
	if _, err := Parse(strings.NewReader("Url,Username\nhttps://example.com,me\n")); err == nil {
		t.Fatal("expected missing Title/Password error")
	}
	if _, err := Parse(strings.NewReader("Title,Username\nSite,me\n")); err == nil {
		t.Fatal("expected missing Password error")
	}
	if _, err := Parse(strings.NewReader("Title,Password\n,secret\n")); err == nil {
		t.Fatal("expected empty Title error")
	}
}

func TestParseRejectsDuplicateColumns(t *testing.T) {
	if _, err := Parse(strings.NewReader("Title,Title,Password\nA,B,secret\n")); err == nil {
		t.Fatal("expected duplicate column error")
	}
}

func TestParseSkipsEmptyRows(t *testing.T) {
	rows, err := Parse(strings.NewReader("Title,Password\nA,secret\n,,,\n"))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(rows) != 1 || rows[0].Title != "A" {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestParseKeepsBareOTP(t *testing.T) {
	rows, err := Parse(strings.NewReader("Title,Password,OTP\nA,secret,JBSWY3DPEHPK3PXP\n"))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if rows[0].OTP != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("otp = %q", rows[0].OTP)
	}
}

func TestParseKeepsWhitespaceInSecrets(t *testing.T) {
	in := "Title,Url,Username,Password,OTP\n" +
		"Fixture,https://example.com,user,  spaced pass  ,  JBSWY3DPEHPK3PXP  \n"
	rows, err := Parse(strings.NewReader(in))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d", len(rows))
	}
	if rows[0].Password != "  spaced pass  " {
		t.Fatalf("password was trimmed: %q", rows[0].Password)
	}
	if rows[0].OTP != "  JBSWY3DPEHPK3PXP  " {
		t.Fatalf("otp was trimmed: %q", rows[0].OTP)
	}
	if rows[0].Username != "user" {
		t.Fatalf("username = %q", rows[0].Username)
	}
}

func TestParseOnePassword8ExportFixture(t *testing.T) {
	f, err := os.Open("testdata/1password8-export.csv")
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer f.Close()
	rows, err := Parse(f)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("rows = %d", len(rows))
	}
	if rows[0].Title != "GitHub" || rows[0].OTP != "JBSWY3DPEHPK3PXP" ||
		rows[0].Tags != "work" || rows[0].Notes != "dev" {
		t.Fatalf("row 0 = %+v", rows[0])
	}
	if rows[1].Title != "Quoted, Site" || rows[1].Password != "  spaced value  " ||
		rows[1].Tags != "a,b" || rows[1].Notes != "first line\nsecond line" {
		t.Fatalf("row 1 = %+v", rows[1])
	}
	if !rows[2].Archived {
		t.Fatalf("archived row not detected: %+v", rows[2])
	}
	if rows[3].Title != "한글 사이트" || rows[3].Username != "사용자" {
		t.Fatalf("row 3 = %+v", rows[3])
	}
}
