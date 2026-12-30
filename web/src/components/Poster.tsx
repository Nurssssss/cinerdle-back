import { useState } from "react";
import type { Movie, Person } from "../api/types";

const image = (size: string, path: string) => `https://image.tmdb.org/t/p/${size}${path}`;

/** Картинка, которая признаётся, что не загрузилась. */
function useImage(path: string | null) {
  const [failed, setFailed] = useState<string | null>(null);
  return { path: path === failed ? null : path, onError: () => setFailed(path) };
}

/** Пока большая картинка едет, на её месте размытая маленькая: она уже есть из поиска. */
function Picture({ path, onError }: { path: string; onError?: () => void }) {
  const [loaded, setLoaded] = useState(false);
  return (
    <>
      {!loaded && <img className="pic__blur" src={image("w92", path)} alt="" />}
      <img
        className="pic__full"
        src={image("w500", path)}
        alt=""
        data-loaded={loaded || undefined}
        onLoad={() => setLoaded(true)}
        onError={onError}
      />
    </>
  );
}

/** Фильм не подошёл: постер вздрагивает и уходит с пустого места. */
export function RefusedPoster({ movie }: { movie: Movie }) {
  return (
    <span className="refused" aria-hidden="true">
      {movie.poster_path && <img src={image("w500", movie.poster_path)} alt="" />}
    </span>
  );
}

/** Большой постер ряда. Название всегда написано под ним, вслух картинку не читаем. */
export function Poster({ movie }: { movie: Movie }) {
  const { path, onError } = useImage(movie.poster_path);
  if (!path) {
    return (
      <div className="pic pic--none" aria-hidden="true">
        {movie.title}
      </div>
    );
  }
  return (
    <div className="pic">
      <Picture path={path} onError={onError} />
    </div>
  );
}

/** Мягкий свет за рядом: размытые цвета самих постеров. Новый набор проступает поверх старого. */
export function Glow({ movies }: { movies: Movie[] }) {
  const key = movies.map(({ id }) => id).join();
  const [layers, setLayers] = useState([{ key, movies }]);
  if (layers.at(-1)!.key !== key) setLayers([...layers.slice(-1), { key, movies }]);
  return (
    <div className="glow" aria-hidden="true">
      {layers.map((layer) => (
        <div className="glow__layer" key={layer.key}>
          {layer.movies.map(({ id, poster_path }) => (
            <span key={id}>{poster_path && <img src={image("w92", poster_path)} alt="" />}</span>
          ))}
        </div>
      ))}
    </div>
  );
}

/** Загружает постер заранее, ничего не показывая. */
export function PosterPreload({ movie }: { movie: Movie }) {
  return movie.poster_path && <img src={image("w500", movie.poster_path)} alt="" hidden />;
}

export function Thumb({ movie }: { movie: Movie }) {
  const { path, onError } = useImage(movie.poster_path);
  if (!path) return <span className="thumb" />;
  return <img className="thumb" src={image("w92", path)} alt="" onError={onError} />;
}

export function Face({ person }: { person: Person }) {
  const { path, onError } = useImage(person.profile_path);
  if (!path) {
    const initials = person.name.split(/\s+/).map((word) => word[0]);
    return (
      <span className="face" aria-hidden="true">
        {initials.slice(0, 2)}
      </span>
    );
  }
  return <img className="face" src={image("w185", path)} alt="" onError={onError} />;
}
