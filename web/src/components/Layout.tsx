import { useEffect, useRef, useState } from "react";
import { Link, Outlet, useLocation, useNavigate } from "react-router";
import type { User } from "../api/types";
import { APP_NAME } from "../config";
import { useAppState, useClient } from "../game/context";
import { playersOf, type Playing } from "../game/state";
import { trackReturn } from "../returnInvite";
import { Dialog } from "./Dialog";
import { Notice } from "./Notice";
import { Rating } from "./Rating";

/** Экраны ожидания: игра приходит им на смену, и кнопка «назад» к ним не возвращает. */
const isWaiting = (path: string) =>
  path === "/search" || path === "/invite" || path.startsWith("/i/");

export function Layout() {
  const client = useClient();
  const { auth, phase, connection } = useAppState();
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const main = useRef<HTMLElement>(null);
  const path = useRef(pathname);

  // Игра началась, восстановлена или закончилась: показываем её, где бы человек ни был.
  const stage = phase.name;
  const shownStage = useRef<string | null>(null);
  useEffect(() => {
    // Только в момент перемены: потом игрок может открыть и другую страницу.
    // navigate меняется при каждом переходе, поэтому одних зависимостей мало.
    if (shownStage.current === stage) return;
    shownStage.current = stage;
    if ((stage === "playing" || stage === "ended") && path.current !== "/game") {
      navigate("/game", { replace: isWaiting(path.current) });
    }
  }, [stage, navigate]);

  // После перехода клавиатура и скринридер продолжают с нового экрана, а не с начала страницы.
  useEffect(() => {
    if (path.current === pathname) return;
    trackReturn(path.current, pathname);
    path.current = pathname;
    window.scrollTo(0, 0);
    if (!main.current?.contains(document.activeElement)) main.current?.focus();
  }, [pathname]);

  const onBoard = phase.name === "playing" && pathname === "/game" && connection !== "replaced";
  const mode = onBoard ? "play" : ["/search", "/invite"].includes(pathname) ? "search" : "page";

  return (
    <div className="layout" data-mode={mode}>
      <header className="header">
        <div className="header__in">
          <Link className="logo" to="/" aria-label={`${APP_NAME}, на главную`}>
            <Logo />
            <span>{APP_NAME}</span>
          </Link>
          {onBoard ? <Duel phase={phase} /> : <Menu pathname={pathname} />}
        </div>
      </header>

      <Banners onBoard={onBoard} />

      <main className="main" ref={main} tabIndex={-1}>
        {auth === "loading" && (
          <div className="two">
            <p className="soft" role="status">
              Загружаем…
            </p>
          </div>
        )}
        {auth === "error" && (
          <Notice
            title="Не удалось подключиться"
            action={
              <button
                type="button"
                className="button button--primary"
                onClick={() => void client.init()}
              >
                Повторить
              </button>
            }
          >
            Сервер не ответил. Проверьте интернет и попробуйте снова.
          </Notice>
        )}
        {auth === "ready" && <Outlet />}
      </main>

      {!onBoard && (
        <footer className="footer">
          <p>
            Продукт использует API{" "}
            <a href="https://www.themoviedb.org/" target="_blank" rel="noreferrer">
              TMDB
            </a>
            , но не одобрен и не сертифицирован TMDB.
          </p>
        </footer>
      )}
    </div>
  );
}

function Logo() {
  return (
    <svg
      width="26"
      height="22"
      viewBox="0 0 26 22"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      aria-hidden="true"
    >
      <rect x="1" y="7" width="10" height="14" rx="1.5" fill="currentColor" />
      <rect x="15" y="7" width="10" height="14" rx="1.5" />
      <path d="M6 4V1h14v3" />
    </svg>
  );
}

const nameWithRating = ({ nickname, rating }: User) => `${nickname}, рейтинг ${rating}`;

function Menu({ pathname }: { pathname: string }) {
  const { auth, user } = useAppState();
  const [rules, setRules] = useState(false);
  const onPlay = ["/", "/game"].includes(pathname) || isWaiting(pathname);
  return (
    <>
      <nav className="menu" aria-label="Меню">
        <Link
          className="menu__item"
          to="/"
          data-on={onPlay || undefined}
          aria-current={onPlay ? "page" : undefined}
        >
          Играть
        </Link>
        <button type="button" className="menu__item" onClick={() => setRules(true)}>
          Правила
        </button>
      </nav>
      <div className="header__end">
        {user?.is_guest && (
          <Link className="header__nick" to="/profile" aria-label={nameWithRating(user)}>
            <span className="header__name">{user.nickname}</span>
            <Rating value={user.rating} />
          </Link>
        )}
        {user && !user.is_guest && (
          <Link className="button button--small" to="/profile" aria-label={nameWithRating(user)}>
            <span className="header__nick">
              <span className="header__name">{user.nickname}</span>
              <Rating value={user.rating} />
            </span>
          </Link>
        )}
        {auth === "ready" && (!user || user.is_guest) && (
          <Link className="button button--small" to="/login">
            Войти
          </Link>
        )}
      </div>
      {rules && <Rules onClose={() => setRules(false)} />}
    </>
  );
}

function Rules({ onClose }: { onClose: () => void }) {
  return (
    <Dialog
      title="Правила"
      onClose={onClose}
      actions={(close) => (
        <button type="button" className="button button--primary" data-autofocus onClick={close}>
          Понятно
        </button>
      )}
    >
      <ul>
        <li>Назовите фильм, где есть кто-то из предыдущего: актёр, режиссёр или композитор.</li>
        <li>Перед игрой есть 5 секунд приготовиться. На ход 30 секунд. Не успели: вы проиграли.</li>
        <li>Фильм не связан? Называйте другой, время идёт дальше.</li>
        <li>
          Во время партии нельзя сворачивать игру и уходить на другую вкладку. Дольше 3 секунд или
          второй раз: поражение.
        </li>
        <li>
          Ход засчитывается сразу всем общим людям двух фильмов. Один человек может связать фильмы
          не больше 4 раз за игру. Потом фильм, где он есть, не подойдёт.
        </li>
        <li>Один фильм нельзя назвать дважды.</li>
        <li>
          Помощь на игру: две подсказки, один раз +15 секунд, один пропуск хода и один блок. Блок
          ставится в первые 10 секунд хода соперника: на этот ход он закрывает человека, который
          связал последние два фильма.
        </li>
        <li>
          У всех сначала рейтинг 1000. Победа его поднимает, поражение снижает. Чем сильнее
          соперник, тем больше прибавка.
        </li>
      </ul>
    </Dialog>
  );
}

function Duel({ phase }: { phase: Playing }) {
  const client = useClient();
  const { user, connection, pending } = useAppState();
  const [asking, setAsking] = useState(false);
  const { me, rival } = playersOf(phase.game, user?.id);
  const surrendering = pending?.type === "surrender";
  const canLeave = connection === "online" && !surrendering;
  return (
    <>
      <div className="menu menu--duel" role="group" aria-label="Игроки">
        {[me, rival].map((player) => {
          const turn = player.id === phase.game.current_turn_user_id;
          return (
            <span
              className="menu__item"
              key={player.id}
              data-on={turn || undefined}
              aria-current={turn || undefined}
            >
              <span className="menu__name" title={player.nickname}>
                {player.nickname}
              </span>
              <Rating value={player.rating} />
            </span>
          );
        })}
      </div>
      <div className="header__end">
        <button
          type="button"
          className="button button--small button--danger-soft"
          disabled={!canLeave}
          onClick={() => setAsking(true)}
        >
          Сдаться
        </button>
      </div>
      {asking && (
        <Dialog
          title="Сдаться?"
          onClose={() => setAsking(false)}
          actions={(close) => (
            <>
              <button
                type="button"
                className="button button--danger"
                disabled={!canLeave}
                onClick={() => {
                  client.surrender();
                  close();
                }}
              >
                Да, сдаться
              </button>
              <button
                type="button"
                className="button button--go"
                data-autofocus
                onClick={close}
              >
                Играть дальше
              </button>
            </>
          )}
        >
          <p className="soft">Победа достанется сопернику.</p>
        </Dialog>
      )}
    </>
  );
}

function Banners({ onBoard }: { onBoard: boolean }) {
  const client = useClient();
  const { connection, phase, notice, invite } = useAppState();
  const { pathname } = useLocation();
  const aboutInvite = pathname === "/invite" || pathname.toLowerCase() === `/i/${invite?.code}`;

  return (
    <>
      {/* Во время игры о связи говорит сам экран игры. */}
      <div role="status">
        {connection === "lost" && !onBoard && (
          <div className="banner">
            <p>Нет связи с сервером. Подключаемся снова…</p>
          </div>
        )}
      </div>
      {connection === "replaced" && pathname !== "/game" && (
        <div className="banner" role="alert">
          <p>Игра открыта в другой вкладке или на другом устройстве.</p>
          <button type="button" className="button button--small" onClick={() => client.connect()}>
            Играть здесь
          </button>
        </div>
      )}
      {phase.name === "playing" && pathname !== "/game" && (
        <div className="banner">
          <p>Игра идёт, время хода тоже.</p>
          <Link className="button button--small" to="/game">
            Вернуться в игру
          </Link>
        </div>
      )}
      {phase.name === "searching" && pathname !== "/search" && (
        <div className="banner">
          <p>Ищем соперника.</p>
          <Link className="button button--small" to="/search">
            Открыть поиск
          </Link>
        </div>
      )}
      {invite && invite.status !== "cancelling" && !aboutInvite && (
        <div className="banner">
          <p>
            {invite.status === "expired"
              ? "Ссылка для друга больше не действует."
              : "Ждём друга по ссылке."}
          </p>
          <Link className="button button--small" to="/invite">
            {invite.status === "expired" ? "Подробнее" : "Открыть ссылку"}
          </Link>
        </div>
      )}
      {notice && (
        <div className="banner" role="alert" key={notice.id}>
          <p>{notice.text}</p>
          <button
            type="button"
            className="button button--small"
            onClick={() => client.closeNotice()}
          >
            Закрыть
          </button>
        </div>
      )}
    </>
  );
}
