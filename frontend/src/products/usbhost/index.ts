import * as Service from '../../../bindings/devicetool/app/service';
import { registerConfigEditor, registerDebugSubtab, registerPage } from '../../shell/pageRegistry';
import RtcmPanel from './RtcmPanel.svelte';
import UsbHostConfigEditor from './UsbHostConfigEditor.svelte';
import UsbHostDriversTab from './UsbHostDriversTab.svelte';
import UsbHostLinkPage from './UsbHostLinkPage.svelte';
import UsbHostTelemetryTab from './UsbHostTelemetryTab.svelte';
import type { DriverInfo } from './types';

registerPage({ id: 'link', product: 'usbhost', title: 'linkPage', icon: 'link', order: 14, component: UsbHostLinkPage });
registerPage({ id: 'rtcm', product: 'usbhost', title: 'shellRtcm', icon: 'sensors', order: 15, component: RtcmPanel });
registerDebugSubtab({
  id: 'telemetry', product: 'usbhost', title: 'debugTelemetryTab', icon: 'heart', order: 10, component: UsbHostTelemetryTab,
});
registerDebugSubtab({
  id: 'drivers', product: 'usbhost', title: 'debugDriversTab', icon: 'usb', order: 20, requiresDeclaration: true,
  component: UsbHostDriversTab,
  load: {
    feature: 'drivers',
    async fetch() {
      const drivers = await Service.InvokeProductAction('driver_list', null) as DriverInfo[] | null;
      return drivers?.length ? drivers : undefined;
    },
  },
});
registerConfigEditor('usbhost', { component: UsbHostConfigEditor });
