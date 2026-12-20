package emulator

import (
	"errors"
	"testing"
)

// The writer of the Go server: bare & in URLs, Previous first, ItemCount without Previous.
const goListing = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<ListOfItems>
  <ItemCount>2</ItemCount>
  <Item>
    <ItemType>Previous</ItemType>
    <UrlPrevious>http://hama.wifiradiofrontier.com/?go=initial</UrlPrevious>
    <UrlPreviousBackUp>http://hama.wifiradiofrontier.com/?go=initial</UrlPreviousBackUp>
  </Item>
  <Item>
    <ItemType>Dir</ItemType>
    <Title>Radio-Browser</Title>
    <UrlDir>http://hama.wifiradiofrontier.com/radio-browser?by=none&term=none</UrlDir>
    <UrlDirBackUp>http://hama.wifiradiofrontier.com/radio-browser?by=none&term=none</UrlDirBackUp>
  </Item>
  <Item>
    <ItemType>Station</ItemType>
    <StationId>1000</StationId>
    <StationName>Some station</StationName>
  </Item>
</ListOfItems>`

// A capture of the real Hama radio (legacy/docs/HamaData.md): &amp; and an octal umlaut.
const hamaListing = `<?xml
    version="1.0"
    encoding="UTF-8"
    standalone="yes"
    ?>
<ListOfItems>
    <ItemCount>
        -1
        </ItemCount>
    <Item>
        <ItemType>
            Dir
            </ItemType>
        <Title>
            Lokal Deutschland
            </Title>
        <UrlDir>
            http://hama.wifiradiofrontier.com/setupapp/hama/asp/BrowseXML/navXML.asp?gofile=LocationLevelFour-Europe-Germany&amp;bkLvl=LocationLevelFour-Europe-GermanyOObkLvlTypeOOl
            </UrlDir>
        </Item>
    <Item>
        <ItemType>
            Dir
            </ItemType>
        <Title>
            M\303\244rchen
            </Title>
        <UrlDir>
            http://hama2.wifiradiofrontier.com/x
            </UrlDir>
        </Item>
</ListOfItems>`

func TestParseGoListing(t *testing.T) {
	l, err := ParseListing([]byte(goListing))
	if err != nil {
		t.Fatal(err)
	}
	if l.Count != "2" || len(l.Items) != 3 {
		t.Fatalf("count %q, %d items", l.Count, len(l.Items))
	}
	if l.Items[0].Type != "Previous" {
		t.Errorf("first item is %q", l.Items[0].Type)
	}
	u, ok := l.Items[1].Get("UrlDir")
	if !ok || u != "http://hama.wifiradiofrontier.com/radio-browser?by=none&term=none" {
		t.Errorf("UrlDir with a bare &: %q, %v", u, ok)
	}
	if id, _ := l.Items[2].Get("StationId"); id != "1000" {
		t.Errorf("StationId %q", id)
	}
	if l.Items[2].Title() != "Some station" {
		t.Errorf("title %q", l.Items[2].Title())
	}
}

func TestParseHamaListing(t *testing.T) {
	l, err := ParseListing([]byte(hamaListing))
	if err != nil {
		t.Fatal(err)
	}
	if l.Count != "-1" || len(l.Items) != 2 {
		t.Fatalf("count %q, %d items", l.Count, len(l.Items))
	}
	u, _ := l.Items[0].Get("UrlDir")
	want := "http://hama.wifiradiofrontier.com/setupapp/hama/asp/BrowseXML/navXML.asp?gofile=LocationLevelFour-Europe-Germany&bkLvl=LocationLevelFour-Europe-GermanyOObkLvlTypeOOl"
	if u != want {
		t.Errorf("UrlDir = %q", u)
	}
	if l.Items[0].Title() != "Lokal Deutschland" {
		t.Errorf("title %q", l.Items[0].Title())
	}
	if l.Items[1].Type != "Dir" {
		t.Errorf("type %q", l.Items[1].Type)
	}
}

func TestParseNoListing(t *testing.T) {
	_, err := ParseListing([]byte("<EncryptedToken>3a3f5ac48a1dab4e</EncryptedToken>"))
	if !errors.Is(err, ErrNoListing) {
		t.Fatalf("want ErrNoListing, got %v", err)
	}
}

func TestParseBrokenListing(t *testing.T) {
	if _, err := ParseListing([]byte("<ListOfItems><Item><ItemType>Dir</ItemType>")); err == nil {
		t.Fatal("want an error for a truncated answer")
	}
}
