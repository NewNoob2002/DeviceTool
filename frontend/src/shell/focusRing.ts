// WebKitGTK 把脚本或对话框移动的焦点一律当作键盘操作，鼠标用户也会看到焦点框；WebView2 会区分来源。
// 这里记录最后一次输入的来源，使两个平台表现一致。
let pointerLast = false;
window.addEventListener('pointerdown', () => { pointerLast = true; }, true);
window.addEventListener('keydown', () => { pointerLast = false; }, true);

/** 在脚本移动焦点或打开、关闭对话框后调用。焦点位置不变；键盘操作仍显示焦点框。 */
export function hideRingAfterPointer(): void {
  const focused = document.activeElement;
  if (!pointerLast || !(focused instanceof HTMLElement) || focused === document.body) return;
  // 对已有焦点的元素再次 focus() 不会更新焦点框，必须先失焦。
  focused.blur();
  const options: FocusOptions & { focusVisible: boolean } = { focusVisible: false, preventScroll: true };
  focused.focus(options);
}
