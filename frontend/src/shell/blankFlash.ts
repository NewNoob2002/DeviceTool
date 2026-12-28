import type { Descriptor } from '../../bindings/devicetool/core/product/models';

interface PortCandidate {
  Port: string;
  Product: string;
  PossibleProducts: string[] | null;
}

/** 列出可在此串口上做空片烧录的产品。空片不应答协议，由用户从中指定。 */
export function blankFlashProducts(candidate: PortCandidate | undefined, products: Descriptor[]): Descriptor[] {
  if (!candidate?.Port) return [];
  const possible = candidate.Product ? [candidate.Product] : candidate.PossibleProducts ?? [];
  return products.filter(p => p.transport.kind === 'serial'
    && !!p.features?.some(f => f.id === 'esp_flash')
    && (possible.length === 0 || possible.includes(p.id)));
}
