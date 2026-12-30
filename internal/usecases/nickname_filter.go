package usecases

import (
	"regexp"
	"strings"
	"unicode"
)

// nicknameLetters: чем в нике подменяют букву из списка запрещённых слов.
// Буквы двух алфавитов, похожие видом или звуком, считаются одинаковыми.
var nicknameLetters = func() map[rune]string {
	alike := map[string]string{
		"аa": "аaә4", "б": "б6b", "вv": "вv8", "гg": "гgғ96", "дd": "дd", "еeэ": "еёeэ3", "з": "зz3",
		"иi": "иіi1", "й": "й", "j": "jй", "к": "кkқ", "лl": "лl1", "мm": "мm", "н": "нnң", "оo": "оoө0",
		"п": "пp", "р": "рpr", "с": "сcs5", "тt": "тt7", "у": "уyuұү", "фf": "фf", "хxh": "хxhһ", "ъ": "ъьb",
		"ь": "ьb", "b": "bвб68", "c": "cс", "k": "kкқ", "n": "nн", "p": "pп", "q": "qк", "r": "rр",
		"s": "sсz5", "u": "uуүұ", "w": "w", "y": "yуй", "z": "zз2",
		// Казахские буквы, без которых слово становится другим: көт и кот.
		"ә": "әаa", "қ": "қ", "ө": "ө", "ң": "ңнn", "і": "іiи1",
	}
	letters := map[rune]string{
		// Одна русская буква может быть записана двумя латинскими.
		'ё': "(?:[ёеeo3о]|yo|jo|ye)", 'ж': "(?:ж|zh)", 'ц': "(?:ц|c|ts)", 'ч': "(?:[ч4]|ch)", 'ш': "(?:[шщw]|sh)",
		'щ': "(?:[щш]|sch|sh)", 'ы': "(?:[ыyі]|ь[іil1])", 'ю': "(?:ю|yu|ju|iu)", 'я': "(?:я|ya|ja|ia)",
	}
	for same, class := range alike {
		for _, letter := range same {
			letters[letter] = "[" + class + "]"
		}
	}
	return letters
}()

const nicknameGap = "[ _-]"

// Группа 1 каждого выражения: само слово без границ вокруг.
var (
	bannedNicknames  = compileBanned()
	allowedNicknames = compileAll(notBanned, func(letters []string) string {
		return "(" + spell(letters, nicknameGap+"*") + ")"
	})
)

func compileBanned() []*regexp.Regexp {
	const (
		start = "(?:^|[ _0-9-])"
		end   = "(?:$|[ _0-9-])"
	)
	whole := func(letters []string) string { // «сука», «су_ка»
		return start + "(" + spell(letters, nicknameGap+"*") + ")" + end
	}
	spaced := func(letters []string) string { // «х у й л о»: по одной букве
		return start + "(" + spell(letters, nicknameGap+"+") + ")"
	}
	list := compileAll(bannedWord, whole)
	list = append(list, compileAll(bannedPrefix, func(letters []string) string {
		return start + "(" + spell(letters, "") + ")|" + whole(letters) + "|" + spaced(letters)
	})...)
	list = append(list, compileAll(bannedAnywhere, func(letters []string) string {
		return "(" + spell(letters, "") + ")|" + whole(letters) + "|" + spaced(letters)
	})...)
	return append(list, regexp.MustCompile("(1488)|(?:^|[^0-9])(1"+nicknameGap+"*4"+nicknameGap+"*8"+nicknameGap+"*8)(?:$|[^0-9])"))
}

func compileAll(words string, pattern func(letters []string) string) []*regexp.Regexp {
	var list []*regexp.Regexp
	for _, word := range strings.Fields(words) {
		var letters []string
		for _, r := range word {
			letter, ok := nicknameLetters[r]
			if '0' <= r && r <= '9' {
				letter, ok = string(r), true
			}
			if !ok {
				panic("список запрещённых ников: неизвестная буква в слове " + word)
			}
			letters = append(letters, letter+"+")
		}
		list = append(list, regexp.MustCompile(pattern(letters)))
	}
	return list
}

func spell(letters []string, gap string) string { return strings.Join(letters, gap) }

// Латинские буквы, которые похожи на совсем другие русские: «HИГГЕР», «nизда».
// Учитываются только рядом с кириллицей, иначе страдают обычные английские слова.
var lookalikes = strings.NewReplacer("h", "н", "n", "п", "u", "и", "r", "г", "b", "в")

// bannedNickname проверяет ник, символы которого уже проверены.
func bannedNickname(nickname string) bool {
	nickname = strings.ToLower(nickname)
	if hasBannedWord(nickname) {
		return true
	}
	mixed := strings.ContainsFunc(nickname, func(r rune) bool { return unicode.Is(unicode.Cyrillic, r) })
	return mixed && hasBannedWord(lookalikes.Replace(nickname))
}

func hasBannedWord(nickname string) bool {
	var allowed [][2]int
	for _, re := range allowedNicknames {
		allowed = append(allowed, spans(re, nickname)...)
	}
	for _, re := range bannedNicknames {
		for _, bad := range spans(re, nickname) {
			if !inside(bad, allowed) {
				return true
			}
		}
	}
	return false
}

func inside(span [2]int, outer [][2]int) bool {
	for _, o := range outer {
		if o[0] <= span[0] && span[1] <= o[1] {
			return true
		}
	}
	return false
}

// spans возвращает места, где сработала любая из групп выражения.
func spans(re *regexp.Regexp, s string) [][2]int {
	var found [][2]int
	for _, m := range re.FindAllStringSubmatchIndex(s, -1) {
		for i := 2; i < len(m); i += 2 {
			if m[i] >= 0 {
				found = append(found, [2]int{m[i], m[i+1]})
			}
		}
	}
	return found
}
