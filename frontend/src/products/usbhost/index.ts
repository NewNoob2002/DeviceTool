import * as Service from '../../../bindings/devicetool/app/service';
import { registerConfigEditor, registerDebugSubtab, registerPage } from '../../shell/pageRegistry';
import RtcmPanel from './RtcmPanel.svelte';
import UsbHostConfigEditor from './UsbHostConfigEditor.svelte';
import UsbHostLinkTab from './UsbHostLinkTab.svelte';
import UsbHostStatsTab from './UsbHostStatsTab.svelte';
import type { DriverInfo } from './types';

registerPage({ id: 'rtcm', product: 'usbhost', title: 'shellRtcm', order: 70, component: RtcmPanel });
registerDebugSubtab({
  id: 'link', product: 'usbhost', title: 'debugLinkTab', order: 10, keepMounted: true, component: UsbHostLinkTab,
  load: {
    feature: 'drivers',
    async fetch() {
      const drivers = await Service.InvokeProductAction('driver_list', null) as DriverInfo[] | null;
      return drivers?.length ? drivers : undefined;
    },
  },
});
registerDebugSubtab({
  id: 'stats', product: 'usbhost', title: 'debugStatsTab', order: 20, features: ['stats', 'link'],
  keepMounted: true, component: UsbHostStatsTab,
});
registerConfigEditor('usbhost', { component: UsbHostConfigEditor });
