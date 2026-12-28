export type VersionRelation = 'same' | 'newer' | 'older' | 'unknown';

type Parsed = { core: number[]; label: string; build: number };

// 只接受可排序的写法：V1.2.3、1.2、V1.0.0-test2。
// git describe（1.0.0-5-gabc）和 idf-v6.1-… 等无法判断先后，按不可比较处理。
const PATTERN = /^v?(\d+)\.(\d+)(?:\.(\d+))?(?:-([a-z]+)[.-]?(\d*))?$/i;

function parse(value: string): Parsed | undefined {
  const m = PATTERN.exec(value.trim());
  if (!m) return undefined;
  const label = (m[4] ?? '').toLowerCase();
  if (label === 'dirty') return undefined;
  return { core: [m[1], m[2], m[3] ?? '0'].map(Number), label, build: Number(m[5] || 0) };
}

function order(a: number, b: number): VersionRelation {
  return a === b ? 'same' : a > b ? 'newer' : 'older';
}

/** 返回镜像版本相对设备当前版本的关系。 */
export function compareFirmwareVersion(image: string, current: string): VersionRelation {
  if (!image || !current) return 'unknown';
  if (image === current) return 'same';
  const a = parse(image);
  const b = parse(current);
  if (!a || !b) return 'unknown';
  for (let i = 0; i < a.core.length; i++) {
    if (a.core[i] !== b.core[i]) return order(a.core[i], b.core[i]);
  }
  // 同一主版本下，正式版新于带后缀的预发布版；不同后缀（test 与 rc）之间没有约定顺序。
  if (a.label !== b.label) return !a.label ? 'newer' : !b.label ? 'older' : 'unknown';
  return order(a.build, b.build);
}
