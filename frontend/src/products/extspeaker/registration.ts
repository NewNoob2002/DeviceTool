export const speakerPage = {
  id: 'speaker', product: 'extspeaker', title: 'speakerPage', icon: 'speaker', order: 15,
} as const;

export const telemetryTab = {
  id: 'telemetry', product: 'extspeaker', title: 'debugTelemetryTab', icon: 'heart', order: 10,
} as const;

export const registersTab = {
  id: 'registers', product: 'extspeaker', title: 'debugRegistersTab', icon: 'grid', order: 30, requiresDeclaration: true,
} as const;
