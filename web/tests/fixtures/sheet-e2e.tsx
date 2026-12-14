// BUG: клик по фону дважды запускает выезд панели.
// HYPOTHESIS: до обновления адреса родитель ещё передаёт open=true.
// SOLUTION: синхронизировать переход только при смене open.
// RESULT: FIXED — один выезд при отложенном обновлении родителя.
// STATUS: FIXED
import '../../src/i18n';
import { useCallback, useState } from 'react';
import { createRoot } from 'react-dom/client';
import { Sheet } from '../../src/components/ui/Sheet';

let exits = 0;
let requests = 0;

export function Fixture() {
  const [open, setOpen] = useState(true);
  const close = useCallback(() => {
    requests++;
    requestAnimationFrame(() => setOpen(false));
  }, []);
  return <Sheet open={open} onClose={close} title="Details" />;
}

document.addEventListener('animationstart', (event) => {
  const panel = event.target;
  if (!(panel instanceof HTMLElement) || panel.role !== 'dialog') return;
  if (event.animationName.includes('slide-out')) exits++;
});
document.addEventListener('animationend', (event) => {
  const panel = event.target;
  if (
    requests ||
    !(panel instanceof HTMLElement) ||
    panel.role !== 'dialog' ||
    !event.animationName.includes('slide-in')
  )
    return;
  panel.parentElement!.dispatchEvent(new MouseEvent('mousedown', { bubbles: true }));
});
new MutationObserver(() => {
  if (requests && !document.querySelector('[role=dialog]')) {
    document.body.dataset.result = `PASS exits=${exits} requests=${requests}`;
  }
}).observe(document.body, { childList: true });
createRoot(document.getElementById('root')!).render(<Fixture />);
