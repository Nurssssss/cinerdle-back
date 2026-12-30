package usecases

import (
	apperrors "cinerdle-back/pkg/errors"
	"errors"
	"testing"
)

const (
	symbolsText = "В нике можно только буквы, цифры, пробел, дефис и подчёркивание"
	bannedText  = "Такой ник нельзя. Выберите другой."
)

func TestNicknameSymbols(t *testing.T) {
	t.Parallel()
	for _, nick := range []string{
		"卐卐", "卍卍卍", "Вася卐", "Вася!", "a.b", "<b>", "Кот🙂", "мир☭", "ab\u200bcd", "ab\u202ecd", "José", "Їжак", "Ўзбек",
		"--", "_ _", "- -", "ab\x00", "ab\xff", "٣٣", "ⅣⅣ", "ｆｏｏ", "А\u0301нна",
	} {
		wantNicknameError(t, nick, symbolsText)
	}
}

func TestNicknameLength(t *testing.T) {
	t.Parallel()
	for _, nick := range []string{"", " я ", "卐", "ааааабббббвввввггггг1"} {
		wantNicknameError(t, nick, "Ник должен быть от 2 до 20 символов")
	}
}

func TestNicknameAllowed(t *testing.T) {
	t.Parallel()
	for _, nick := range []string{
		"Скипидар", "Команда", "Оскорбин", "Хулио", "Сабля", "Scunthorpe", "Dickens", "Класс", "Нурсултан", "Әлия",
		"Player_1", "Max88", "ӘҒҚҢӨҰҮҺІ", "әғқңөұүһі", "Ёжик", "Анна-Мария", "007", "Я1",
		// Близкие к корням из списка.
		"Себастьян", "Sebastian", "Требовал", "Колебался", "Дебаты", "Хлебушек", "Погребальный", "Bluebeard", "Rueben",
		"Мандарин", "Мандалорец", "Amanda", "Саманда", "Барсук", "Сукачёв", "Сукно", "Хулиган", "Хуан", "Хуарес",
		"Застрахуй", "Не психуй", "Дух Уйгура", "Петух у йода", "Ke Huy Quan", "Астрахань", "Джоплин", "Joplin",
		"Мудрец", "Изумруд", "Хитчкок", "Hitchcock", "Peacock", "Педро", "Педикюр", "Гомер", "Гомельчанин", "Гомосапиенс",
		"Нигерия", "Nigeria", "Монтенегро", "Негрони", "Жидкий", "Хачатурян", "Хачапури", "Хачик", "Хохлома", "Хохлов",
		"Чуркин", "Назира", "Назым", "Nazira", "Нация", "Ум нации", "Антифашист", "Хайльбронн", "Зигзаг", "Зигмунд",
		"Therapist", "Grape", "Slutsky", "Слуцк", "Ashitaka", "Yamashita", "Takeshi", "Cocktail", "Raccoon", "Tycoon",
		"Насреддин", "Насрат", "Сигурд", "Котакбай", "Кот", "Кот Баюн", "Жалапеньо", "Оскорблять", "Употреблять",
		"Фагот", "Факел", "Факультет", "Шерлок", "Путаница", "Спутан", "Сучок", "Бляха", "Курвиметр", "Минетта",
		"2014-88", "Игрок 1a2b3c4d", "Гость7", "Аниме", "Her", "Rahul", "Hull", "Hello", "Butch", "Hugger", "Wallaby", "Huygens", "Thuja", "Lapidary",
		"Раки", "Гимназист", "Сандрочка", "Дрочук", "Крыжополь", "Руссу", "Кацапов", "Хохлушкин", "Стебануть", "Штрихуй", "Gown",
	} {
		if got, err := cleanNickname(nick); err != nil || got != nick {
			t.Errorf("%q: %q, %v", nick, got, err)
		}
	}
	if got, err := cleanNickname("  Вася \u00a0 Пупкин "); err != nil || got != "Вася Пупкин" {
		t.Errorf("пробелы: %q, %v", got, err)
	}
}

func TestNicknameBanned(t *testing.T) {
	t.Parallel()
	for _, nick := range []string{
		// Нацизм.
		"1488", "Вася1488", "14 88", "14-88", "1_4_8_8", "14881488", "hitler", "Гитлер", "Adolf Hitler", "H1tl3r", "Г и т л е р",
		"Гитлер2", "хитлер", "sieg heil", "SiegHeil", "Зиг Хайль", "зига", "Nazi", "Нацист", "свастика", "Himmler", "white power",
		// Расизм и ксенофобия.
		"nigger", "nlgger", "HИГГЕР", "N1gg3r", "nigga", "ниггер", "ни-ггер", "НИГЕР", "ниггggер", "n i g g e r", "жид", "Жиды", "хач", "чурка",
		"черножопый", "узкоглазый", "чучмек", "pindos", "пиндос", "kike", "калбит",
		// Сексизм и гомофобия.
		"шлюха", "шлюхи", "Шалава", "whore", "wh0re", "slut", "bitch", "B1tch", "cunt", "проститутка", "сучка",
		"пидор", "Пидoр", "п1дор", "пидарас", "Скипидарас", "ПИИИДОР", "pidor", "педик", "гомик", "гомосек", "faggot", "fag",
		// Мат.
		"хуй", "xуй", "XYЙ", "х-у-й", "ху й", "хууууй", "Похуй", "huy", "нахуй", "хуйло", "хуесос", "пизда", "nизда", "пuзда", "шалaBa", "hui", "ПИ3ДА", "п_и_з_д_а",
		"pizdec", "бля", "блять", "блядь", "blyat", "сука", "cyka", "СуКа", "suka", "ебать", "ёбаный", "eбaть", "е6ать", "заебал",
		"долбоёб", "долбаеб", "уёбок", "мудак", "муд4к", "манда", "гандон", "дрочер", "др04ер", "залупа", "говно", "жопа",
		"fuck", "FuCk", "fuuuck", "f_u_c_k", "motherfucker", "фак", "shit", "asshole", "cocksucker",
		"қотақ", "котак", "котакбас", "көт", "сіктір", "сиктир", "сігейін", "жәлеп", "қаншық", "амыңа",
	} {
		wantNicknameError(t, nick, bannedText)
	}
}

func wantNicknameError(t *testing.T, nick, message string) {
	t.Helper()
	got, err := cleanNickname(nick)
	var appErr *apperrors.AppError
	if !errors.As(err, &appErr) || appErr.Code != "invalid_input" || appErr.Message != message {
		t.Errorf("%q: %q, %v", nick, got, err)
	}
}
