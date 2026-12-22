import assert from 'node:assert/strict';
import test from 'node:test';
import { translateMessage, translator } from '../src/i18n.ts';
import { speakerAudioNotice, speakerMode, speakerModeNotice, validSpeakerHW, validSpeakerPN, validSpeakerSerial, type SpeakerState } from '../src/products/extspeaker/types.ts';

const ready: SpeakerState = { Mode: 0, Tone: 0, TestTone: 0, Volume: 60, AudioReady: true };

test('charge-only standby and shutdown have dedicated ExtSpeaker notices', () => {
  assert.equal(speakerMode(1, translator('zh-CN')), '仅充电（待机）');
  assert.equal(speakerMode(1, translator('en')), 'Charge-only standby');
  assert.equal(speakerModeNotice(1), 'speakerChargeOnlyControls');
  assert.equal(speakerAudioNotice({ ...ready, Mode: 1, AudioReady: false }), 'speakerChargeOnlyControls');
  assert.equal(speakerAudioNotice({ ...ready, Mode: 2, AudioReady: false }), 'speakerOffControls');
  assert.equal(speakerModeNotice(0), undefined);
  assert.equal(speakerModeNotice(99), undefined);
});

test('normal operation distinguishes unavailable audio and zero volume', () => {
  assert.equal(speakerAudioNotice({ ...ready, AudioReady: false }), 'speakerAudioUnavailable');
  assert.equal(speakerAudioNotice({ ...ready, Volume: 0 }), 'speakerAudioMuted');
  assert.equal(speakerAudioNotice(ready), undefined);
  assert.equal(speakerAudioNotice(undefined), undefined);
});

test('ExtSpeaker firmware errors retain the status code in both languages', () => {
  const raw = 'dbg1: CONFIG_SET returned DEVICE_ERROR (7)';
  const msg = `i18n:${JSON.stringify(['backend.speaker.normalModeRequired', { error: raw }])}`;
  const en = translateMessage(msg, translator('en'));
  const zh = translateMessage(msg, translator('zh-CN'));
  assert.match(en, /charge-only standby/);
  assert.match(zh, /仅充电/);
  assert(en.includes(raw));
  assert(zh.includes(raw));
});

test('ExtSpeaker identity validation enforces length and charset rules', () => {
  assert(validSpeakerSerial('SPK0001'));
  assert(validSpeakerSerial('0123456789abcdef'));
  assert(!validSpeakerSerial(''));
  assert(!validSpeakerSerial('0123456789abcdefg'));
  assert(!validSpeakerSerial('SPK-01'));
  assert(validSpeakerPN('P2-BUZ.1'));
  assert(validSpeakerPN('P2-SPK.01-RevA12'));
  assert(!validSpeakerPN('P2_BUZ'));
  assert(!validSpeakerPN('P2-SPK.01-RevA123'));
  assert(validSpeakerHW('V1.0'));
  assert(!validSpeakerHW('V1-0'));
  assert(!validSpeakerHW('V1.2.3.4.5.6.7.89'));
});
