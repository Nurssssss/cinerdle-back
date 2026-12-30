# Киногик

Игра для двоих: по очереди называйте фильмы, связанные общим актёром, режиссёром или композитором. На ход 30 секунд.

Сервер на Go, база PostgreSQL, сайт на React (`web/`), фильмы из TMDb. Договорённость между сервером и сайтом: [docs/API.md](docs/API.md).

## Локальный запуск

Нужны Go 1.26, Node 24 и PostgreSQL 13 или новее.

```sh
createdb kinogik          # новая пустая база
cp env.example .env        # если .env уже есть, просто дополните его
```

В `.env` заполните `TMDB_API_KEY`, `JWT_SECRET` и `DATABASE_URL`, например
`postgres://ИМЯ@localhost:5432/kinogik?sslmode=disable`. Затем:

```sh
go run ./cmd/api                          # сервер на http://localhost:8080
cd web && npm ci && npm run dev           # сайт, адрес покажет Vite
```

Таблицы создаются при старте. Если в базе уже есть таблицы от старой версии проекта, сервер откажется запускаться и ничего в ней не изменит: создайте новую базу.

После первого запуска сервер около минуты загружает из TMDb пул стартовых фильмов. Пока он пуст, игра не начнётся, игроки увидят сообщение об этом.

**Какой Origin разрешён.** Сервер принимает изменяющие запросы и WebSocket только с собственного адреса (`http://localhost:8080`) и с адреса из `APPBASE_URL`. Vite проксирует `/api` и сам подставляет Origin сервера, настраивать ничего не нужно. Если сервер работает на другом адресе, задайте его в `web` через `VITE_API_TARGET`.

Чтобы сервер сам отдавал сайт, как в рабочей версии: `cd web && npm run build`, затем `WEB_DIR=web/dist go run ./cmd/api`.

### Без ключа TMDb и интернета

В одном терминале `go run ./cmd/faketmdb` (49 известных фильмов, постеров нет), в другом:

```sh
TMDB_BASE_URL=http://127.0.0.1:8090/3 TMDB_API_KEY=fake go run ./cmd/api
```

Берите для этого отдельную базу: номера фильмов выдуманы и испортят кэш настоящих.

### Тесты

```sh
createdb kinogik_test
TEST_DATABASE_URL='postgres://ИМЯ@localhost:5432/kinogik_test?sslmode=disable' go test -race ./...
```

Без `TEST_DATABASE_URL` тесты с базой пропускаются.

## Выкладка на VPS

Нужен сервер с Docker, открытые порты 80 и 443 и домен, A-запись которого указывает на сервер.

```sh
git clone АДРЕС_РЕПОЗИТОРИЯ kinogik && cd kinogik
cp env.example .env && chmod 600 .env
```

В `.env` заполните `DOMAIN`, `POSTGRES_PASSWORD`, `JWT_SECRET`, `TMDB_API_KEY` и, если нужны регистрация и восстановление пароля, `SMTP_*`. Остальное compose задаёт сам.

```sh
docker compose up -d --build
docker compose logs -f app
curl https://ДОМЕН/api/v1/healthz      # {"status":"ok"}
```

Сертификат HTTPS Caddy получит сам. База наружу не открыта.

Обновление: `git pull && docker compose up -d --build`. Идущие игры при этом отменяются без поражения для игроков.

- Запускайте ровно один экземпляр `app`: игры и очередь живут в памяти процесса.
- Пароль базы запоминается при первом запуске. Если поменять `POSTGRES_PASSWORD` потом, сервер к базе не подключится.
- Смена `JWT_SECRET` разлогинит всех; гости потеряют доступ к своей статистике.
- Ссылка для сброса пароля строится из `APPBASE_URL`. Если адрес не задан, восстановление пароля отвечает `email_unavailable`.
- Общий предел писем: `MAIL_PER_HOUR` (100) и `MAIL_PER_DAY` (300). Поставьте не больше, чем разрешает ваш почтовый сервис. Когда предел достигнут, в журнале появляется «достигнут общий предел писем», а регистрация и сброс пароля отвечают `email_unavailable`. Перезапуск обнуляет счёт.
- «Всплеск неудачных входов» в журнале означает 20 и больше неудач за минуту: похоже на подбор паролей.
- Приглашения в игру с другом живут в памяти сервера: перезапуск их удаляет.
- Почтовый сервис обычно требует подтвердить домен (SPF, DKIM), иначе письма попадут в спам. Порт 465 использует TLS сразу, остальные переходят на него через STARTTLS.

## Резервная копия базы

Создать:

```sh
mkdir -p backups
docker compose exec -T db pg_dump -U kinogik -Fc kinogik > backups/kinogik-$(date +%F).dump
```

Храните копии не только на этом сервере. Чтобы делать копию каждую ночь, добавьте в `crontab -e` (знак `%` там экранируется):

```
0 4 * * * cd /путь/к/kinogik && docker compose exec -T db pg_dump -U kinogik -Fc kinogik > backups/kinogik-$(date +\%F).dump
```

Восстановить (**текущие данные будут заменены**):

```sh
docker compose stop app
docker compose exec -T db pg_restore -U kinogik -d kinogik --clean --if-exists --exit-on-error < backups/ФАЙЛ.dump
docker compose start app
```
