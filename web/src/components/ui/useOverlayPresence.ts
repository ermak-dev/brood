import { useCallback, useEffect, useEffectEvent, useRef, useState } from 'react';
import { lockScroll, unlockScroll } from './scrollLock';

export function useOverlayPresence(open: boolean, onClose: () => void, duration: number) {
  const [isVisible, setIsVisible] = useState(false);
  const [isClosing, setIsClosing] = useState(false);
  const closeTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  const startClose = useCallback(
    (notifyParent: boolean) => {
      if (closeTimerRef.current !== null) return;
      setIsClosing(true);
      closeTimerRef.current = window.setTimeout(() => {
        setIsVisible(false);
        closeTimerRef.current = null;
        if (notifyParent) {
          onClose();
        }
      }, duration);
    },
    [onClose, duration]
  );

  // Только смена open начинает переход. После onClose адрес может обновиться
  // позже таймера: до этого панель должна оставаться в конечном кадре выхода.
  const syncPresence = useEffectEvent(() => {
    if (!open) {
      if (isVisible) startClose(false);
      return;
    }
    if (closeTimerRef.current !== null) {
      window.clearTimeout(closeTimerRef.current);
      closeTimerRef.current = null;
    }
    setIsVisible(true);
    setIsClosing(false);
  });

  useEffect(() => {
    let cancelled = false;
    queueMicrotask(() => {
      if (!cancelled) syncPresence();
    });
    return () => {
      cancelled = true;
    };
  }, [open]);

  useEffect(() => {
    return () => {
      if (closeTimerRef.current !== null) {
        window.clearTimeout(closeTimerRef.current);
      }
    };
  }, []);

  const shouldLockScroll = open || isVisible;

  useEffect(() => {
    if (!shouldLockScroll) return;
    lockScroll();
    return () => unlockScroll();
  }, [shouldLockScroll]);

  return { isVisible, isClosing, startClose };
}
