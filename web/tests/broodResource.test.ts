import { afterEach, beforeEach, expect, jest, test } from 'bun:test';
import { act, createElement } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { useResource } from '@/features/brood/hooks';
import { triggerHeaderRefresh } from '@/hooks/useHeaderRefresh';
import i18n from '@/i18n';
import { agentsApi } from '@/services/brood/agents';
import { accessApi } from '@/services/brood/access';
import { installTestDOM } from './helpers/dom';

let restore: () => void;
let root: Root;
let container: HTMLElement;
const env = globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean };
const priorAct = env.IS_REACT_ACT_ENVIRONMENT;

beforeEach(() => {
  restore = installTestDOM();
  env.IS_REACT_ACT_ENVIRONMENT = true;
  container = document.createElement('div');
  root = createRoot(container);
  jest.useFakeTimers();
});

afterEach(() => {
  act(() => root.unmount());
  jest.useRealTimers();
  env.IS_REACT_ACT_ENVIRONMENT = priorAct;
  restore();
});

type Loader = (signal?: AbortSignal) => Promise<string>;

function Probe({ load }: { load: Loader }) {
  const { data, loading, error } = useResource(load, 4000);
  return loading ? 'loading' : `${data ?? ''}${error}`;
}

async function advance(ms: number) {
  await act(async () => {
    jest.advanceTimersByTime(ms);
  });
}

// BUG: При ответах за 6 с таблица остаётся в состоянии загрузки.
// HYPOTHESIS: Каждый тик через 4 с делает предыдущий запрос устаревшим.
// SOLUTION: Пропускаем тики, пока не завершился актуальный запрос.
// RESULT: FIXED — ответы видны на 6-й и 14-й секундах.
// STATUS: FIXED
test('slow responses reach the table between polling ticks', async () => {
  let calls = 0;
  const load = () => {
    const value = String(++calls);
    return new Promise<string>((resolve) => setTimeout(() => resolve(value), 6000));
  };
  act(() => root.render(createElement(Probe, { load })));
  await advance(6000);
  expect(container.textContent).toBe('1');
  expect(calls).toBe(1);
  await advance(8000);
  expect(container.textContent).toBe('2');
  expect(calls).toBe(2);
});

test('header refresh supersedes a pending load and failed polls keep the data', async () => {
  let calls = 0;
  const load = async () => {
    if (++calls === 1)
      return new Promise<string>((resolve) => setTimeout(() => resolve('old'), 2000));
    if (calls === 2)
      return new Promise<string>((resolve) => setTimeout(() => resolve('new'), 6000));
    throw new Error(' offline');
  };
  act(() => root.render(createElement(Probe, { load })));
  const refreshed = triggerHeaderRefresh();
  await advance(2000);
  await advance(4000);
  await refreshed;
  expect(container.textContent).toBe('new');
  await advance(2000);
  expect(container.textContent).toBe('new offline');
});

// BUG: Зависший запрос навсегда блокирует опрос списка.
// HYPOTHESIS: Пока fetch не завершится, хук пропускает все тики.
// SOLUTION: Через 30 с отменяем fetch опрашиваемого списка через AbortController.
// RESULT: FIXED — отмена на 30-й секунде, новые данные на 32-й.
// STATUS: FIXED
test('a stuck agent fetch is aborted and the next poll reaches the table', async () => {
  const original = globalThis.fetch;
  let calls = 0;
  let aborted = false;
  globalThis.fetch = (async (_url, init) => {
    if (++calls > 1) return Response.json([]);
    return new Promise<Response>((_, reject) => {
      init?.signal?.addEventListener('abort', () => {
        aborted = true;
        reject(init.signal?.reason);
      });
    });
  }) as typeof fetch;
  try {
    const load: Loader = async (signal) => String((await agentsApi.list(signal)).length);
    act(() => root.render(createElement(Probe, { load })));
    await advance(30000);
    expect(aborted).toBe(true);
    expect(container.textContent).toBe(i18n.t('login.error_timeout'));
    await advance(2000);
    expect(container.textContent).toBe('0');
    expect(calls).toBe(2);
  } finally {
    globalThis.fetch = original;
  }
});

test('changing project cancels the old image fetch and ignores its late result', async () => {
  const original = globalThis.fetch;
  let first: AbortSignal | null | undefined;
  globalThis.fetch = (async (url, init) => {
    if (String(url).includes('/old/')) {
      first = init?.signal;
      await new Promise((resolve) => setTimeout(resolve, 2000));
      return Response.json({ items: [{}] });
    }
    return Response.json({ items: [] });
  }) as typeof fetch;
  try {
    const images =
      (id: string): Loader =>
      async (signal) =>
        String((await accessApi.images(id, signal)).length);
    act(() => root.render(createElement(Probe, { load: images('old') })));
    await act(async () => root.render(createElement(Probe, { load: images('new') })));
    expect(first?.aborted).toBe(true);
    expect(container.textContent).toBe('0');
    await advance(2000);
    expect(container.textContent).toBe('0');
  } finally {
    globalThis.fetch = original;
  }
});

test('a successful tick clears the error and returning to the tab polls immediately', async () => {
  let calls = 0;
  const load = async () => {
    if (++calls === 2) throw new Error(' offline');
    return String(calls);
  };
  await act(async () => root.render(createElement(Probe, { load })));
  await advance(4000);
  expect(container.textContent).toBe('1 offline');
  await advance(4000);
  expect(container.textContent).toBe('3');
  const setHidden = (hidden: boolean) => {
    Object.defineProperty(document, 'hidden', { value: hidden, configurable: true });
    document.dispatchEvent(new window.Event('visibilitychange'));
  };
  try {
    act(() => setHidden(true));
    await advance(8000);
    expect(calls).toBe(3);
    await act(async () => setHidden(false));
    expect(container.textContent).toBe('4');
  } finally {
    Reflect.deleteProperty(document, 'hidden');
  }
});
