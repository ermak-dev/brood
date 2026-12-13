import { mock, spyOn } from 'bun:test';
import { act, createElement } from 'react';
import { createRoot } from 'react-dom/client';
import '@/i18n';
import { apiClient } from '@/services/api';
import { useNotificationStore } from '@/stores';
import { installTestDOM } from './dom';

let cleanup: (() => void) | undefined;
export function cleanupAuthHook() {
  cleanup?.();
  cleanup = undefined;
  mock.restore();
}

export function mountAuthHook<T>(useHook: () => T) {
  const restore = installTestDOM();
  const priorEvent = globalThis.Event;
  globalThis.Event = window.Event;
  const env = globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean };
  const prior = env.IS_REACT_ACT_ENVIRONMENT;
  env.IS_REACT_ACT_ENVIRONMENT = true;
  const root = createRoot(document.createElement('div'));
  const store = useNotificationStore.getState();
  const notify = mock(() => {});
  useNotificationStore.setState({ showNotification: notify });
  let revision = 1;
  spyOn(apiClient, 'getConnectionRevision').mockImplementation(() => revision);
  cleanup = () => {
    act(() => root.unmount());
    useNotificationStore.setState(store);
    env.IS_REACT_ACT_ENVIRONMENT = prior;
    globalThis.Event = priorEvent;
    restore();
  };
  let current: T;
  function Probe() {
    current = useHook();
    return null;
  }
  act(() => root.render(createElement(Probe)));
  return {
    get current() {
      return current;
    },
    notify,
    confirm: () => useNotificationStore.getState().confirmation.options?.onConfirm(),
    switchConnection() {
      revision++;
    },
  };
}
