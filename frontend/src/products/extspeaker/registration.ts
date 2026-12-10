export const speakerPage = {
  id: 'speaker', product: 'extspeaker', title: 'speakerPage', order: 15,
} as const;

export const telemetryTab = {
  id: 'telemetry', product: 'extspeaker', title: 'debugTelemetryTab', order: 10,
} as const;

export const registersTab = {
  id: 'registers', product: 'extspeaker', title: 'debugRegistersTab', order: 30, requiresDeclaration: true,
} as const;
