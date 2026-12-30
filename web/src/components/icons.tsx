import type { ReactNode } from "react";

const icon = (shape: ReactNode) => (
  <svg
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    strokeWidth="1.8"
    strokeLinecap="round"
    strokeLinejoin="round"
    aria-hidden="true"
  >
    {shape}
  </svg>
);

/** Человек и строки: список людей. */
export const PeopleIcon = () =>
  icon(
    <>
      <circle cx="8" cy="8" r="3.2" />
      <path d="M2.5 19c0-3.2 2.3-5.4 5.5-5.4s5.5 2.2 5.5 5.4M16.5 7.5h5M16.5 12h5M17.5 16.5h4" />
    </>,
  );
export const ClockIcon = () =>
  icon(
    <>
      <circle cx="12" cy="13" r="8" />
      <path d="M12 8.8V13l2.8 1.9M9.5 2.5h5" />
    </>,
  );
export const SkipIcon = () => icon(<path d="m4 6 6 6-6 6M11.5 6l6 6-6 6M20.5 6v12" />);
export const WallIcon = () =>
  icon(
    <>
      <rect x="3" y="4.5" width="18" height="15" rx="1.8" />
      <path d="M3 9.5h18M3 14.5h18M12 4.5v5M8 9.5v5M16 9.5v5M12 14.5v5" />
    </>,
  );
export const LockIcon = () =>
  icon(
    <>
      <rect x="5" y="11" width="14" height="9" rx="2" fill="currentColor" />
      <path d="M8 11V8a4 4 0 0 1 8 0v3" />
    </>,
  );
export const CrossIcon = () => icon(<path d="m6 6 12 12M18 6 6 18" />);
/** Пьедестал: место среди игроков. */
export const RankIcon = () => icon(<path d="M4 20v-6h5v6M9 20V5h6v15M15 20v-9h5v9M2.5 20h19" />);
