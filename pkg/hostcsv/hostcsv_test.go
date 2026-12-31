package hostcsv

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf16"
)

func read(t *testing.T, s string) File {
	t.Helper()
	f, err := Read(strings.NewReader(s))
	if err != nil {
		t.Fatalf("%q: %v", s, err)
	}
	return f
}

func TestRead(t *testing.T) {
	want := []Row{{Line: 2, Name: "web, one", Addr: "10.0.0.1", Port: 2222, User: "root", Category: "Work"}, {Line: 4, Addr: "db.example.com"}}
	u16 := binary.LittleEndian.AppendUint16(nil, 0xfeff)
	for _, c := range utf16.Encode([]rune("name\taddress\tport\tuser\tcategory\r\nweb, one\t10.0.0.1\t2222\troot\tWork\r\n\r\n\tdb.example.com\t\t\t\r\n")) {
		u16 = binary.LittleEndian.AppendUint16(u16, c)
	}
	for name, s := range map[string]string{
		"comma":     "name,address,port,user,category\n\"web, one\",10.0.0.1,2222,root,Work\n\n,db.example.com,,,\n",
		"semicolon": "\ufeffCategory; IP ;Port;Name;User\r\nWork;10.0.0.1;2222;web, one;root\r\n;;;;\r\n;db.example.com\r\n",
		"utf-16":    string(u16),
	} {
		f := read(t, s)
		if fmt.Sprint(f.Rows) != fmt.Sprint(want) || f.Password {
			t.Errorf("%s: %+v", name, f)
		}
	}
	// Excel's own first line, Arabic titles, and passwords that aren't read.
	f := read(t, "sep=;\r\nالاسم;العنوان;المنفذ;المستخدم;كلمة المرور;التصنيف\r\nويب;10.0.0.1;;root;s3cret;العمل\r\n")
	if len(f.Rows) != 1 || f.Rows[0].Name != "ويب" || f.Rows[0].Category != "العمل" || !f.Password || strings.Contains(fmt.Sprint(f), "s3cret") {
		t.Errorf("%+v", f)
	}
	// Without titles.
	if f = read(t, "web,10.0.0.1,22,root\n"); f.Rows[0].Addr != "10.0.0.1" || f.Rows[0].User != "root" {
		t.Errorf("%+v", f)
	}
	if f = read(t, "10.0.0.1\n10.0.0.2\n"); len(f.Rows) != 2 || f.Rows[1].Addr != "10.0.0.2" {
		t.Errorf("%+v", f)
	}
}

func TestBadRows(t *testing.T) {
	for in, want := range map[string]Problem{
		"a,,22": NoAddr, "a,root@h,22": BadAddr, "a,h:22,": BadAddr, "a,h/x,": BadAddr, "a,-oProxyCommand=x,": BadAddr, "a,::1,22": OK, "a,[fe80::1],22": OK,
		"a,h,0": BadPort, "a,h,70000": BadPort, "a,h,ssh": BadPort, "a\x1b[31m,h,22": BadText, "a,h,22," + strings.Repeat("x", 300): BadText, "a\u202e,h,22": BadText, "a,خادم.مثال,": OK,
	} {
		if r := read(t, "name,address,port,user\n"+in+"\n").Rows[0]; r.Problem != want {
			t.Errorf("%q: %+v, want %d", in, r, want)
		}
	}
}

func TestNotAFile(t *testing.T) {
	for in, want := range map[string]error{
		"PK\x03\x04xl/workbook.xml": ErrNotCSV, "a\x00b": ErrNotCSV, "name,address\n\xe3\xcf\xe3\xcf,h\n": ErrEncoding,
		"": ErrEmpty, "name,address\n": ErrEmpty, strings.Repeat("h\n", maxRows+1): ErrTooBig, strings.Repeat("x", maxSize+1): ErrTooBig,
	} {
		if _, err := Read(strings.NewReader(in)); !errors.Is(err, want) {
			t.Errorf("%.20q: %v, want %v", in, err, want)
		}
	}
	for _, ar := range []bool{false, true} {
		f := read(t, string(Template(ar))+"n,h,22,u,c\n")
		if len(f.Rows) != 3 || f.Rows[0].Problem != Example || f.Rows[1].Problem != Example {
			t.Fatalf("the examples: %+v", f)
		}
		if r := f.Rows[2]; r.Problem != OK || r.Name+r.Addr+r.User+r.Category != "nhuc" || r.Port != 22 {
			t.Errorf("the template: %+v", f)
		}
	}
}

func FuzzRead(f *testing.F) {
	f.Add("name,address,port\na,b,22\n")
	f.Fuzz(func(t *testing.T, s string) { Read(strings.NewReader(s)) })
}

// What Write makes comes back as it was.
func TestWrite(t *testing.T) {
	rows := []Row{
		{Name: "web, \"one\"", Addr: "10.0.0.1", Port: 2222, User: "root", Category: "Work; more"},
		{Addr: "fe80::1", Port: 22, User: "a"},
		{Name: "=1+1", Addr: "db.internal", User: "@x", Category: "-old"},
		{Name: "'=2", Addr: "خادم.مثال", Port: 1, User: "'quoted'", Category: "العمل"},
		{Name: "name", Addr: "address", User: "user"},
	}
	for _, ar := range []bool{false, true} {
		b, err := Write(rows, ar)
		if err != nil {
			t.Fatal(err)
		}
		f := read(t, string(b))
		if len(f.Rows) != len(rows) {
			t.Fatalf("%+v", f)
		}
		for i, r := range f.Rows {
			if r.Line = 0; r != rows[i] {
				t.Errorf("%+v, want %+v", r, rows[i])
			}
		}
		for line := range strings.Lines(string(b)) {
			if strings.HasPrefix(line, "=") || strings.Contains(line, ",@") || strings.Contains(line, ",-") {
				t.Errorf("a spreadsheet would run %q", line)
			}
		}
	}
	b, _ := Write([]Row{{Name: "a\nb\u202e" + strings.Repeat("ج", 200), Addr: "h"}}, false)
	if r := read(t, string(b)).Rows[0]; r.Problem != OK || !strings.HasPrefix(r.Name, "abج") {
		t.Errorf("%+v", r)
	}
	if _, err := Write(make([]Row, maxRows+1), false); !errors.Is(err, ErrTooBig) {
		t.Error(err)
	}
}
