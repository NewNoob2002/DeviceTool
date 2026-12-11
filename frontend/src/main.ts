import { Window } from '@wailsio/runtime';
import { mount, tick } from 'svelte';
import './pages';
import './products';
import App from './shell/App.svelte';
import './styles.css';

mount(App, { target: document.getElementById('app')! });

function dismissSplash(): void {
  const splash = document.getElementById('boot-splash');
  if (!splash) return;
  const reduced = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
  if (reduced) {
    splash.remove();
    return;
  }
  const remove = () => splash.remove();
  // 保留极短的过渡展示，随后平滑淡出，避免一帧闪烁。
  window.setTimeout(() => {
    splash.classList.add('is-leaving');
    splash.addEventListener('transitionend', remove, { once: true });
    window.setTimeout(remove, 280);
  }, 240);
}

void tick().then(() => {
  let frame = requestAnimationFrame(() => {
    frame = requestAnimationFrame(show);
  });
  // 隐藏的 WebView 可能暂停动画帧。壳层已经挂载时仍可请求显示。
  const timer = window.setTimeout(show, 150);
  let shown = false;

  async function show() {
    if (shown) return;
    shown = true;
    cancelAnimationFrame(frame);
    window.clearTimeout(timer);
    try {
      await Window.Show();
    } catch (error) {
      console.warn('DeviceTool window readiness:', error);
    } finally {
      dismissSplash();
    }
  }
});
