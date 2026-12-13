import { useLayoutEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { animate } from 'motion/mini';
import { prefersReducedMotion } from '@/hooks/motion';
import { useActionBarHeightVar } from '@/hooks/useActionBarHeightVar';
import styles from './FloatingActionBar.module.scss';

const center = 'translateX(-50%)';
const below = `${center} translateY(56px)`;
const easeOut = (p: number) => 1 - (1 - p) ** 4;
const easeIn = (p: number) => p ** 3;

export function FloatingActionBar({
  visible,
  heightVariable,
  width,
  role,
  label,
  children,
}: {
  visible: boolean;
  heightVariable: string;
  width: number;
  role: 'toolbar' | 'group';
  label: string;
  children: ReactNode;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const [present, setPresent] = useState(false);
  const mounted = visible || present;
  useActionBarHeightVar(ref, heightVariable, mounted);

  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    if (visible) setPresent(true);
    const reduced = prefersReducedMotion();
    const opacity = visible ? [0, 1] : [1, 0];
    const transform = visible ? [below, center] : [center, below];
    if (reduced) el.style.transform = center;
    let active = true;
    const animation = animate(el, reduced ? { opacity } : { opacity, transform }, {
      duration: reduced ? (visible ? 0.15 : 0.12) : visible ? 0.28 : 0.22,
      ease: reduced ? 'linear' : visible ? easeOut : easeIn,
      onComplete: () => {
        if (!active) return;
        if (!visible) return setPresent(false);
        el.style.transform = center;
        el.style.opacity = '1';
      },
    });
    return () => {
      active = false;
      animation.stop();
    };
  }, [visible]);

  if (!mounted || typeof document === 'undefined') return null;
  return createPortal(
    <div
      className={styles.container}
      ref={ref}
      style={{ '--bar-width': `${width}px` } as CSSProperties}
    >
      <div
        className={styles.bar}
        role={role}
        aria-label={label}
        aria-orientation={role === 'toolbar' ? 'horizontal' : undefined}
      >
        {children}
      </div>
    </div>,
    document.body
  );
}
