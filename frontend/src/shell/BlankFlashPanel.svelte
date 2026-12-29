<script lang="ts">
  import type { ImagePreview } from '../../bindings/devicetool/app/models';
  import type { Descriptor } from '../../bindings/devicetool/core/product/models';
  import { hex } from '../display';
  import { t } from '../i18n';
  import Icon from './Icon.svelte';

  let { port, products, image: selected, busy, choose, flash }: {
    port: string;
    products: Descriptor[];
    image: ImagePreview | null;
    busy: boolean;
    choose: (product: string) => void;
    flash: (product: string, appOnly: boolean) => void;
  } = $props();

  let chosenProduct = $state('');
  let accepted = $state(false);
  let appOnly = $state(false);

  const product = $derived(products.some(p => p.id === chosenProduct) ? chosenProduct : products[0]?.id ?? '');
  const image = $derived(selected?.BlankFor && selected.BlankFor === product ? selected : null);
  const ready = $derived(!!image && accepted && (image.Bootable || appOnly));

  function reset() {
    accepted = false;
    appOnly = false;
  }
</script>

<section class="panel">
  <div class="panel-header">
    <h3><Icon name="memory" size={18} />{$t('blankTitle')}</h3>
    <button onclick={() => { reset(); choose(product); }} disabled={busy || !product}>
      <Icon name="folder" size={16} />
      {$t('upgradeChooseImage')}
    </button>
  </div>
  <p class="muted">{$t('blankIntro')}</p>
  <dl>
    <dt>{$t('blankPort')}</dt><dd class="mono">{port}</dd>
    <dt><label for="blank-product">{$t('blankProduct')}</label></dt>
    <dd>
      <select id="blank-product" value={product} disabled={busy}
        onchange={event => { reset(); chosenProduct = event.currentTarget.value; }}>
        {#each products as p (p.id)}<option value={p.id}>{p.name}</option>{/each}
      </select>
    </dd>
  </dl>
  <p class="muted">{$t('blankProductHelp')}</p>

  {#if image}
    <div class="image-name"><strong>{image.Name}</strong><span class="mono muted">{image.Size.toLocaleString()} B</span></div>
    <dl>
      <dt>{$t('upgradeImageVersion')}</dt><dd>{image.Version || '—'}</dd>
      <dt>{$t('upgradeDirectProject')}</dt><dd>{image.ProjectName || '—'}</dd>
      <dt>{$t('upgradeDirectFormat')}</dt><dd>{image.Format}</dd>
      <dt>{$t('upgradeDirectOffset')}</dt><dd class="mono">{hex(image.FlashOffset)}</dd>
    </dl>
    {#if image.Bootable}
      <p class="ok">{$t('blankBootable')}</p>
      {#if image.ErasedData?.length}
        <p class="inline-warning warn">{$t('blankErased', { names: image.ErasedData.join(', ') })}</p>
      {/if}
    {:else}
      <p class="inline-warning warn">{$t('blankAppOnly')}</p>
      <label class="confirm"><input type="checkbox" bind:checked={appOnly} disabled={busy} /> {$t('blankAppOnlyConfirm')}</label>
    {/if}
    <label class="confirm"><input type="checkbox" bind:checked={accepted} disabled={busy} /> {$t('blankConfirm')}</label>
  {:else}
    <p class="muted">{$t('blankChooseHelp')}</p>
  {/if}

  <div class="actions">
    <button class="primary" disabled={busy || !ready} title={ready ? undefined : $t('blankNotReady')}
      onclick={() => { const only = appOnly; reset(); flash(product, only); }}>
      <Icon name="upgrade" size={16} />
      {$t('blankStart')}
    </button>
  </div>
</section>
