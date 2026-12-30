-- В никах теперь только русские, казахские и английские буквы, цифры, пробел, дефис
-- и подчёркивание (cleanNickname). Кто назвался иначе, получает «Игрок» и часть
-- своего id. Аккаунты и статистика остаются. Символы перечислены, а не заданы
-- диапазоном: так результат не зависит от настроек языка базы.
CREATE FUNCTION pg_temp.bad_nickname(nickname TEXT) RETURNS BOOLEAN LANGUAGE sql IMMUTABLE AS $$
    SELECT translate(nickname,
            'абвгдеёжзийклмнопрстуфхцчшщъыьэюяАБВГДЕЁЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯ'
            'әғқңөұүһіӘҒҚҢӨҰҮҺІ'
            'abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789 _-', '') <> ''
        OR translate(nickname, ' _-', '') = ''
$$;

DO $$
DECLARE
    player RECORD;
    part   TEXT;
BEGIN
    FOR player IN SELECT id FROM users WHERE pg_temp.bad_nickname(nickname) ORDER BY id LOOP
        -- Первые 8 знаков id. Если такой ник занят или в нём вышло 1488, берём следующие.
        SELECT piece INTO STRICT part
        FROM (SELECT shift, substr(replace(player.id::text, '-', ''), shift, 8) AS piece
              FROM generate_series(1, 25) AS shift) AS pieces
        WHERE piece NOT LIKE '%1488%'
          AND NOT EXISTS (SELECT 1 FROM users WHERE nickname_key = 'игрок ' || piece)
        ORDER BY shift
        LIMIT 1;
        UPDATE users SET nickname = 'Игрок ' || part, nickname_key = 'игрок ' || part, updated_at = now()
        WHERE id = player.id;
    END LOOP;
END
$$;

-- Незавершённые регистрации: ник из заявки попадает в аккаунт без новой проверки.
UPDATE registrations SET nickname = 'Игрок ' || substr(id::text, 1, 8)
WHERE pg_temp.bad_nickname(nickname);

DROP FUNCTION pg_temp.bad_nickname(TEXT);
