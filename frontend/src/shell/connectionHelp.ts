import type { Transport } from '../../bindings/devicetool/core/product/models';
import type { MessageKey } from '../i18n';
import { hex } from '../display.ts';

export interface ConnectionHelp {
  usb: boolean;
  badge: string;
  message: MessageKey;
  vid: string;
}

/** 按产品传输描述选择连接指引：原生 USB、带 USB-Serial 桥片的串口，或外接 RS232 适配器。 */
export function connectionHelp(transport: Transport): ConnectionHelp {
  const vid = transport.vid === undefined ? '' : hex(transport.vid, 4);
  if (transport.kind === 'usb') {
    return { usb: true, badge: vid ? `USB ${vid}` : 'USB', message: 'shellUsbHelp', vid };
  }
  if ((transport.usb_bridges?.length ?? 0) > 0) {
    const badge = transport.boot_baud && !transport.auto_baud ? `USB-Serial · ${transport.boot_baud}` : 'USB-Serial';
    return { usb: false, badge, message: 'shellUsbSerialHelp', vid };
  }
  return { usb: false, badge: 'RS232 / UART', message: 'shellSerialHelp', vid };
}
