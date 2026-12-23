import { writable } from 'svelte/store';

/** 设备参数版本。参数配置页以外的操作写入参数后递增，参数配置页据此重新读取。 */
export const configRevision = writable(0);

export function markConfigChanged() {
  configRevision.update(value => value + 1);
}
