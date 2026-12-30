package app_test

import "testing"

func TestNicknameRules(t *testing.T) {
	t.Parallel()
	s := newSite(t, nil)
	s.account(t, "old@example.com", "Старожил")
	b := s.browser(t)
	b.guest("Гость")
	for nick, message := range map[string]string{
		"卐卐":   "В нике можно только буквы, цифры, пробел, дефис и подчёркивание",
		"1488": "Такой ник нельзя. Выберите другой.",
	} {
		for _, call := range []struct {
			method, path string
			body         object
		}{
			{"POST", "/auth/guest", object{"nickname": nick}},
			{"POST", "/auth/register", object{"nickname": nick, "email": "new@example.com", "password": "password1"}},
			{"PATCH", "/me", object{"nickname": nick}},
		} {
			out := b.want(400, "invalid_input", call.method, call.path, call.body)
			if got := out["error"].(object)["message"]; got != message {
				t.Errorf("%s %s: %v", call.path, nick, got)
			}
		}
	}

	// Старый аккаунт с ником, который теперь запрещён, входит как раньше.
	if _, err := s.db.Exec("UPDATE users SET nickname = '卐卐', nickname_key = '卐卐' WHERE email = 'old@example.com'"); err != nil {
		t.Fatal(err)
	}
	old := s.browser(t)
	old.want(200, "", "POST", "/auth/login", object{"email": "old@example.com", "password": "password1"})
	if user := old.want(200, "", "GET", "/me", nil)["user"].(object); user["nickname"] != "卐卐" {
		t.Fatal(user)
	}
}
