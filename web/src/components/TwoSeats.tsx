import { Row, Slot } from "./Row";

/** Два места за столом: моё занято, второе ждёт соперника. */
type Props = {
  nickname: string | undefined;
  /** Что происходит на пустом месте, например «Ищем соперника». */
  waiting: string;
  /** Сколько уже ждём, в секундах. */
  seconds?: number;
};

const clock = (seconds: number) =>
  `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;

export function TwoSeats({ nickname, waiting, seconds }: Props) {
  return (
    <div aria-hidden="true">
      <Row
        chain={[]}
        label=""
        places={2}
        slot={
          <>
            <Slot index={0} filled>
              <span className="pic__name">{nickname}</span>
            </Slot>
            <Slot index={1}>
              <span className="pic__name pic__wait">
                <span className="spinner" />
                {waiting}
                {seconds !== undefined && <span className="pic__clock">{clock(seconds)}</span>}
              </span>
            </Slot>
          </>
        }
      />
    </div>
  );
}
