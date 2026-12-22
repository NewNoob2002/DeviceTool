/** mulberry32：可由种子重放的伪随机数，返回 [0, 1)。 */
function random(seed: number): () => number {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let x = Math.imul(a ^ (a >>> 15), a | 1);
    x ^= x + Math.imul(x ^ (x >>> 7), x | 61);
    return ((x ^ (x >>> 14)) >>> 0) / 4294967296;
  };
}

export class Rng {
  private readonly next: () => number;
  constructor(seed: number) { this.next = random(seed); }
  int(limit: number): number { return Math.floor(this.next() * limit); }
  bool(): boolean { return this.next() < 0.5; }
  pick<T>(values: readonly T[]): T { return values[this.int(values.length)]; }
}

/** 与 internal/proptest 使用相同的环境变量；失败信息包含重放命令。 */
export async function forAll(trials: number, property: (rng: Rng) => void | Promise<void>): Promise<void> {
  const seed = Number(process.env.DEVICETOOL_PROP_SEED || 20261222);
  const scale = Number(process.env.DEVICETOOL_PROP_SCALE || 1);
  if (!Number.isSafeInteger(seed) || !Number.isSafeInteger(scale) || scale < 0) throw new Error('invalid DEVICETOOL_PROP_* value');
  for (let i = 0; i < Math.max(trials * scale, 1); i++) {
    try {
      await property(new Rng(seed + i));
    } catch (cause) {
      throw new Error(`replay: DEVICETOOL_PROP_SEED=${seed + i} DEVICETOOL_PROP_SCALE=0 npm test\n${cause}`, { cause });
    }
  }
}
