<script lang="ts">
  import type { Valuation } from '../../lib/api/ledger'
  import { formatLedgerDecimal as dec } from '../../lib/utils/decimal'
  import { formatTaipei } from '../../lib/utils/ledgerTime'
  import { excludedText, navText, priceStatusLabel, valuationGapText } from '../../lib/utils/valuation'

  // T-098 7.3「淨值」卡：切點、已入帳現金、持股市值、應收、應付、淨值（不完整時列缺口），下方是每檔持股的價格與狀態。
  // 7.4：應收股利（除息之後、入帳之前；那一檔用含息價且算進淨值時⛔ 不另計）。
  // 只顯示現在的估值；過去切點與上界只由 API 提供。

  export let valuation: Valuation | null = null
  export let error = ''
  export let loading = false
</script>

<div class="bg-panel border border-border rounded-xl p-4 space-y-3" data-testid="valuation-card">
  <div class="flex items-baseline justify-between gap-2">
    <h2 class="text-white text-sm font-semibold">淨值（TWD）</h2>
    {#if valuation}<span class="text-muted text-xs" data-testid="valuation-as-of">切點 {formatTaipei(valuation.as_of)}</span>{/if}
  </div>
  {#if error}
    <p class="text-rise text-sm" data-testid="valuation-error">{error}</p>
  {:else if !valuation}
    {#if loading}<p class="text-muted text-xs">載入中…</p>{/if}
  {:else}
    <div class="grid grid-cols-2 md:grid-cols-6 gap-2 text-sm">
      <div><p class="text-muted text-xs">已入帳現金</p><p class="text-white font-mono" data-testid="valuation-cash">{valuation.cash === null ? '未開帳' : dec(valuation.cash)}</p></div>
      <div><p class="text-muted text-xs">持股市值</p><p class="text-white font-mono" data-testid="valuation-holdings">{dec(valuation.holdings_value)}</p></div>
      <div><p class="text-muted text-xs">應收（待交割）</p><p class="text-white font-mono" data-testid="valuation-receivable">{dec(valuation.receivable)}</p></div>
      <div><p class="text-muted text-xs">應收股利</p><p class="text-white font-mono" data-testid="valuation-dividend-receivable">{dec(valuation.dividend_receivable)}</p></div>
      <div><p class="text-muted text-xs">應付（待交割）</p><p class="text-white font-mono" data-testid="valuation-payable">{dec(valuation.payable)}</p></div>
      <div>
        <p class="text-muted text-xs">淨值</p>
        <p class="font-mono {valuation.complete ? 'text-white' : 'text-yellow-300'}" data-testid="valuation-nav">{navText(valuation)}</p>
      </div>
    </div>
    {#if !valuation.complete}
      <div class="border border-yellow-700 rounded p-2 space-y-1 text-xs" data-testid="valuation-gaps">
        <p class="text-yellow-300">淨值不完整：已知項目合計 <span class="font-mono" data-testid="valuation-known">{dec(valuation.known_total)}</span>
          {#if valuation.excluded.length > 0}（不含 {valuation.excluded.map(excludedText).join('、')}）{/if}</p>
        <ul class="list-disc pl-4 text-yellow-200">
          {#each valuation.gaps as gap}
            <li data-testid="valuation-gap" data-code={gap.code}>{valuationGapText(gap, valuation)}</li>
          {/each}
        </ul>
      </div>
    {/if}
    {#if valuation.dividends.length > 0}
      <ul class="text-xs space-y-0.5" data-testid="valuation-dividends">
        {#each valuation.dividends as d}
          <li class={d.included ? 'text-white' : 'text-muted'} data-testid="valuation-dividend" data-included={d.included}>
            股利 #{d.dividend_id} {d.symbol} · 除息 {d.ex_date} · 預計發放 {d.expected_pay_date} · {d.received ? '實收' : '預估'} <span class="font-mono">{dec(d.amount)}</span>
            {#if d.received}· 已入帳、{formatTaipei(d.cash_effective_at)} 生效{/if}
            {#if d.overdue}<span class="text-yellow-300">· 逾期</span>{/if}
            {#if d.in_price}· 仍用含息價，股利已在市值裡、未另計應收{/if}
          </li>
        {/each}
      </ul>
    {/if}
    {#if valuation.holdings.length > 0}
      <table class="w-full text-xs" data-testid="valuation-holdings-table">
        <thead><tr class="text-muted text-left"><th class="px-2">標的</th><th class="px-2 text-right">股數</th><th class="px-2 text-right">價格</th><th class="px-2">行情日期</th><th class="px-2">狀態</th><th class="px-2 text-right">市值</th></tr></thead>
        <tbody>
          {#each valuation.holdings as h}
            <tr class="text-white" data-testid="valuation-holding" data-status={h.price_status}>
              <td class="px-2">{h.symbol}</td>
              <td class="px-2 text-right font-mono">{dec(h.shares)}</td>
              <td class="px-2 text-right font-mono">{h.price === null ? '—' : dec(h.price)}</td>
              <td class="px-2">{h.price_date ?? '—'}</td>
              <td class="px-2 {h.price_status === 'ok' ? 'text-green-300' : 'text-yellow-300'}">{priceStatusLabel[h.price_status] ?? h.price_status}</td>
              <td class="px-2 text-right font-mono {h.included ? '' : 'text-muted'}">{h.market_value === null ? '—' : dec(h.market_value)}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
    <p class="text-muted text-xs">
      應有行情日 {valuation.market.expected_date ?? '未知'}（13:30 起用當日收盤）。待收款的可用時間仍以券商為準。
    </p>
  {/if}
</div>
