package hyphen

import (
	"reflect"
	"testing"
	"testing/fstest"

	"github.com/go-text/typesetting/language"
)

// def test_inserted():
//     """Test the ``inserted`` method."""
//     dic = pyphen.Pyphen(lang='nl_NL')
//     assert dic.inserted('lettergrepen') == 'let-ter-gre-pen'

// def test_wrap():
//     """Test the ``wrap`` method."""
//     dic = pyphen.Pyphen(lang='nl_NL')
//     assert dic.wrap('autobandventieldopje', 11) == (
//         'autoband-', 'ventieldopje')

func TestIterate(t *testing.T) {
	dic := NewHyphener(language.NewLanguage("nl_NL"), 2, 2)
	exp := []string{"Amster", "Am"}
	got := dic.Iterate("Amsterdam", "")
	if !reflect.DeepEqual(exp, got) {
		t.Fatalf("expected %v, got %v", exp, got)
	}
}

// gopdfgo: węgierski słownik LibreOffice z wzorcami zastępującymi litery (sz/sz=) nie jest już wbudowany
// (licencje GPL, LGPL, MPL; ADR 0024), więc składnię sprawdzamy na słowniku w pamięci.
func TestAlternative(t *testing.T) {
	fsys := fstest.MapFS{"hu.dic": {Data: []byte("UTF-8\n1li\nis5sza/sz=,2,1\n")}}
	data, err := parseHyphDic(fsys, "hu.dic")
	if err != nil {
		t.Fatal(err)
	}
	dic := Hyphener{hd: hyphDic{data: data, cache: map[string][]dataOrInt{}}, left: 1, right: 1}
	for word, exp := range map[string][]string{"kulissza": {"kulisz", "ku"}, "KULISSZA": {"KULISZ", "KU"}} {
		if got := dic.Iterate(word, ""); !reflect.DeepEqual(exp, got) {
			t.Fatalf("%s: expected %v, got %v", word, exp, got)
		}
	}
}

func TestFallbackDict(t *testing.T) {
	dic := NewHyphener(language.NewLanguage("nl_NL-variant"), 2, 2)
	exp := []string{"Amster", "Am"}
	got := dic.Iterate("Amsterdam", "")
	if !reflect.DeepEqual(exp, got) {
		t.Fatalf("expected %v, got %v", exp, got)
	}
}

// def test_personal_dict():
//     """Test a personal dict."""
//     dic = pyphen.Pyphen(lang='fr')
//     assert dic.inserted('autobandventieldopje') != 'au-to-band-ven-tiel-dop-je'
//     pyphen.LANGUAGES['fr'] = pyphen.LANGUAGES['nl_NL']
//     dic = pyphen.Pyphen(lang='fr')
//     assert dic.inserted('autobandventieldopje') == 'au-to-band-ven-tiel-dop-je'

// def test_left_right():
//     """Test the ``left`` and ``right`` parameters."""
//     dic = pyphen.Pyphen(lang='nl_NL')
//     assert dic.inserted('lettergrepen') == 'let-ter-gre-pen'
//     dic = pyphen.Pyphen(lang='nl_NL', left=4)
//     assert dic.inserted('lettergrepen') == 'letter-gre-pen'
//     dic = pyphen.Pyphen(lang='nl_NL', right=4)
//     assert dic.inserted('lettergrepen') == 'let-ter-grepen'
//     dic = pyphen.Pyphen(lang='nl_NL', left=4, right=4)
//     assert dic.inserted('lettergrepen') == 'letter-grepen'

// def test_filename():
//     """Test the ``filename`` parameter."""
//     dic = pyphen.Pyphen(filename=pyphen.LANGUAGES['nl_NL'])
//     assert dic.inserted('lettergrepen') == 'let-ter-gre-pen'

// def test_upper():
//     """Test uppercase."""
//     dic = pyphen.Pyphen(lang='nl_NL')
//     assert dic.inserted('LETTERGREPEN') == 'LET-TER-GRE-PEN'

// def test_upper_alternative():
//     """Test uppercase with alternative parser."""
//     dic = pyphen.Pyphen(lang='hu', left=1, right=1)
//     assert tuple(dic.iterate('KULISSZA')) == (
//         ('KULISZ', 'SZA'), ('KU', 'LISSZA'))
//     assert dic.inserted('KULISSZA') == 'KU-LISZ-SZA'

// def test_all_dictionaries():
//     """Test that all included dictionaries can be parsed."""
//     for lang in pyphen.LANGUAGES:
//         pyphen.Pyphen(lang=lang)

func TestFallback(t *testing.T) {
	if LanguageFallback(language.NewLanguage("en")) != language.NewLanguage("en") {
		t.Fatal("unexpected fallback")
	}
	if LanguageFallback(language.NewLanguage("en_US")) != language.NewLanguage("en_US") {
		t.Fatal("unexpected fallback")
	}
	if LanguageFallback(language.NewLanguage("en_FR")) != language.NewLanguage("en") {
		t.Fatal("unexpected fallback")
	}
	// gopdfgo: słowników serbskich nie ma (licencje GPL i LPPL, ADR 0024); region i pismo jak dla pt
	if LanguageFallback(language.NewLanguage("pt-Latn-BR")) != language.NewLanguage("pt") {
		t.Fatal("unexpected fallback")
	}
	if LanguageFallback(language.NewLanguage("sr-Latn")) != "" {
		t.Fatal("unexpected fallback")
	}
	if LanguageFallback(language.NewLanguage("fr-Latn-FR")) != language.NewLanguage("fr") {
		t.Fatal("unexpected fallback")
	}
	if LanguageFallback(language.NewLanguage("en-US_variant1-x")) != language.NewLanguage("en_US") {
		t.Fatal("unexpected fallback")
	}
}

func TestCache(t *testing.T) {
	dic := NewHyphener("fr", 2, 2)
	dic.Iterate("éléphant", "")
	if len(dic.hd.cache) == 0 {
		t.Fatal("missing cache")
	}
}

func TestUnicode(t *testing.T) {
	dictionary := NewHyphener("fr", 2, 2)
	res := dictionary.Iterate("hyphénation", "")
	if !reflect.DeepEqual(res, []string{"hyphéna", "hyphé", "hy"}) {
		t.Fatal()
	}
}

// gopdfgo: węgierskie „eddze” dzieli się „edz-dze”: zmiana zaczyna się dwa znaki przed miejscem podziału.
func TestAlternativeIndex(t *testing.T) {
	data, err := parseHyphDicBytes([]byte("UTF-8\nd3d1ze/dz=,1,1\n"))
	if err != nil {
		t.Fatal(err)
	}
	dic := Hyphener{hd: hyphDic{data: data, cache: map[string][]dataOrInt{}}, left: 1, right: 1}
	if got := dic.Iterate("eddze", ""); !reflect.DeepEqual(got, []string{"edz", "edz"}) {
		t.Fatal(got)
	}
}

// gopdfgo: błędny słownik wywołującego kończył renderowanie paniką.
func TestBrokenAlternative(t *testing.T) {
	for _, line := range []string{"a1b=c/d=e", "a1b/d=e,1", "a1b/d=e,1,1,1", "a1b/d=e,x,1"} {
		if err := SetUserDictionaries(map[string][]byte{"xx": []byte(line)}); err == nil {
			t.Errorf("%q bez błędu", line)
		}
	}
	for _, line := range []string{"a1b/d=e,99,1", "a1b/d=e,-99,1"} {
		data, err := parseHyphDicBytes([]byte(line))
		if err != nil {
			t.Fatal(err)
		}
		dic := Hyphener{hd: hyphDic{data: data, cache: map[string][]dataOrInt{}}, left: 1, right: 1}
		if got := dic.Iterate("xabx", ""); len(got) != 0 {
			t.Errorf("%q: %v", line, got)
		}
	}
}
