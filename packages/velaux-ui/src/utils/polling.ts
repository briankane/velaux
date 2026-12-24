import { useEffect, useMemo, useRef, useState } from 'react';

// Failure is why a call failed: the server's code and message, or neither where it was not reached.
export type Failure = { code?: number; message?: string };

export const failureOf = (e: any): Failure => ({ code: e?.BusinessCode, message: e?.Message });

// Polled is what was last read, and why the latest read failed, if it did.
export type Polled<T> = { data?: T; failure?: Failure };

type PollerOptions<T> = {
  load: () => Promise<T>;
  // every is how long to rest between reads, in milliseconds.
  every: number | ((data?: T) => number);
  // going is whether data may still change.
  going: (data: T) => boolean;
  // gone is whether a failure means there is nothing to read any more.
  gone?: (failure: Failure) => boolean;
  visible: () => boolean;
  onChange: (state: Polled<T>) => void;
};

// createPoller reads at once, then every so often while what it read may change and the page is on screen. A failed read
// keeps what was read before, and is tried again.
export function createPoller<T>(o: PollerOptions<T>) {
  let state: Polled<T> = {};
  let run = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let stopped = false;

  const wanted = () =>
    !stopped && (state.failure ? !o.gone?.(state.failure) : state.data !== undefined && o.going(state.data));
  const schedule = () => {
    clearTimeout(timer);
    if (wanted() && o.visible()) {
      timer = setTimeout(read, typeof o.every === 'function' ? o.every(state.data) : o.every);
    }
  };
  const settle = (id: number, next: Polled<T>) => {
    // An answer overtaken by a later read is dropped.
    if (id === run && !stopped) {
      state = next;
      o.onChange(state);
      schedule();
    }
  };
  function read(): Promise<void> {
    clearTimeout(timer);
    const id = ++run;
    return o.load().then(
      (data) => settle(id, { data }),
      (e) => {
        const failure = failureOf(e);
        settle(id, { data: o.gone?.(failure) ? undefined : state.data, failure });
      }
    );
  }
  return {
    read,
    // shown is to be called when the page comes back on screen.
    shown: () => {
      if (wanted()) {
        read();
      }
    },
    // hidden is to be called when the page leaves the screen.
    hidden: () => clearTimeout(timer),
    stop: () => {
      stopped = true;
      clearTimeout(timer);
    },
  };
}

type Options<T> = Pick<PollerOptions<T>, 'load' | 'every' | 'going' | 'gone'>;

// usePolled polls for as long as the component shows, afresh for each key. With no key it waits for one.
export function usePolled<T>(
  key: string | undefined,
  options: Options<T>
): Polled<T> & { reload: () => Promise<void> } {
  const [state, setState] = useState<{ key?: string } & Polled<T>>({});
  const latest = useRef(options);
  latest.current = options;
  const poller = useRef<ReturnType<typeof createPoller>>();
  useEffect(() => {
    if (key === undefined) {
      return undefined;
    }
    const p = createPoller<T>({
      load: () => latest.current.load(),
      every: latest.current.every,
      going: (data) => latest.current.going(data),
      gone: (failure) => !!latest.current.gone?.(failure),
      visible: () => document.visibilityState === 'visible',
      onChange: (next) => setState({ key, ...next }),
    });
    poller.current = p;
    const onVisibility = () => (document.visibilityState === 'visible' ? p.shown() : p.hidden());
    document.addEventListener('visibilitychange', onVisibility);
    p.read();
    return () => {
      document.removeEventListener('visibilitychange', onVisibility);
      p.stop();
    };
  }, [key]);
  const reload = useMemo(() => () => poller.current?.read() || Promise.resolve(), []);
  // What was read for another key is not this one's.
  return state.key === key ? { data: state.data, failure: state.failure, reload } : { reload };
}
