<script lang="ts">
  import { onMount } from 'svelte'
  import Layout from '../components/layout/Layout.svelte'
  import ValuationCard from '../components/ledger/ValuationCard.svelte'
  import { ApiError } from '../lib/api/client'
  import { listPortfolios, type Portfolio } from '../lib/api/portfolios'
  import {
    getCashAccount, getValuation, ledgerCodeLabel, ledgerPaths, listCashEvents, listOpeningCandidates, listSettlementGaps, listSettlements,
    type CashAccount, type Valuation, type CashEvent, type CashWriteResult, type CancelTradeResult, type CreateSettlementResult,
    type SettlementTrade, type TradeSettlement,
  } from '../lib/api/ledger'
  import { ledgerOps, opsChanged, describeUnconfirmed, UNSUPPORTED_MESSAGE, SUPERSEDED_MESSAGE, type FrozenOp, type LedgerOutcome } from '../lib/ledgerOps'
  import { selectedPortfolioID } from '../lib/stores/portfolio'
  import { formatLedgerDecimal as dec, parseLedgerDecimal } from '../lib/utils/decimal'
  import { formatTaipei, isDateInput, taipeiInputToRFC3339, taipeiNowInput, taipeiToday } from '../lib/utils/ledgerTime'

  // T-098 7.2「帳務」頁：現金帳（開帳、餘額、入出金與更正、明細）、待交割（確認、撤銷）、缺口、期初待交割，
  // 以及這個 portfolio 所有未確認的帳務操作（含各標的的成交），可逐筆用原內容重送。
  // 7.3：最上方的「淨值」卡（GET /valuation），寫入成功後跟其他區塊一起重新載入。
  // 寫入一律經過 ledgerOps（凍結請求、冪等鍵、跨分頁寫入鎖）。

  let portfolios: Portfolio[] = []
  let pageError = ''
  // 載入錯誤另外記：重新載入成功只清它，⛔ 不清掉操作的錯誤（例如 SETTLEMENT_EXISTS 後重新載入）
  let loadError = ''
  let notice = ''
  let loading = false
  let loadSeq = 0

  let account: CashAccount | null = null
  let initialized = false
  let events: CashEvent[] = []
  let settlements: TradeSettlement[] = []
  let gaps: SettlementTrade[] = []
  let candidates: SettlementTrade[] = []
  let cutoff: string | null = null
  let candidateFilter = { symbol: '', from: '' }
  // T-098 7.3：淨值卡。估值失敗只影響這張卡（⛔ 不擋其他區塊）。
  let valuation: Valuation | null = null
  let valuationError = ''

  const supported = ledgerOps.supported()
  let busy = false
  let pendingOps: FrozenOp[] = []
  // 每把鍵最近一次的未確認原因（只在這個頁面的記憶體；重新整理後一律當成未確認）
  let opNotes: Record<string, { text: string; conflict: boolean }> = {}

  $: pid = $selectedPortfolioID
  $: selectedPortfolio = portfolios.find((p) => p.id === pid) ?? null
  $: canWrite = supported && !!selectedPortfolio?.can_write
  $: $opsChanged, pendingOps = pid > 0 ? ledgerOps.list(pid) : []
  $: pendingScopes = new Set(pendingOps.map((op) => op.scope))

  const emptyOpen = () => ({ amount: '', effectiveAt: taipeiNowInput(), reason: '', evidence: '' })
  const emptyCash = () => ({ type: 'DEPOSIT', amount: '', effectiveAt: taipeiNowInput(), seq: '0', reason: '', evidence: '' })
  let openForm = emptyOpen()
  let cashForm = emptyCash()
  let confirmForm: Record<number, { effectiveAt: string; seq: string; reason: string; evidence: string }> = {}
  let cancelForm: Record<number, { reason: string }> = {}
  function without<T>(m: Record<number, T>, id: number): Record<number, T> {
    const { [id]: _, ...rest } = m
    return rest
  }
  let dateForm: Record<number, string> = {}

  onMount(async () => {
    try {
      portfolios = await listPortfolios()
      if (portfolios.length > 0 && !portfolios.some((p) => p.id === $selectedPortfolioID)) selectedPortfolioID.set(portfolios[0].id)
    } catch (err) {
      pageError = err instanceof ApiError ? err.message : '載入 Portfolio 失敗'
    }
    await loadAll()
  })

  async function loadAll() {
    const p = $selectedPortfolioID
    const mySeq = ++loadSeq
    if (p <= 0) return
    loading = true
    const valuationLoad = getValuation(p).then(
      (v) => ({ v, err: '' }),
      (err) => ({ v: null, err: err instanceof ApiError ? err.message : '載入淨值失敗' }),
    )
    try {
      const [acc, evs, sts, gs, cands] = await Promise.all([
        getCashAccount(p), listCashEvents(p, 50), listSettlements(p), listSettlementGaps(p),
        listOpeningCandidates(p, candidateFilter),
      ])
      if (mySeq !== loadSeq || p !== $selectedPortfolioID) return
      initialized = acc.initialized
      account = acc.account
      events = evs
      settlements = sts
      gaps = gs
      candidates = cands.trades
      cutoff = cands.cutoff
      loadError = ''
    } catch (err) {
      if (mySeq !== loadSeq) return
      loadError = err instanceof ApiError ? err.message : '載入帳務失敗'
    } finally {
      const val = await valuationLoad
      if (mySeq === loadSeq && p === $selectedPortfolioID) {
        valuation = val.v
        valuationError = val.err
      }
      if (mySeq === loadSeq) loading = false
    }
  }

  async function changePortfolio(e: Event) {
    const next = Number((e.currentTarget as HTMLSelectElement).value)
    if (!next) return
    selectedPortfolioID.set(next)
    account = null
    initialized = false
    events = []; settlements = []; gaps = []; candidates = []
    valuation = null; valuationError = ''
    notice = ''
    await loadAll()
  }

  function rejectionText(err: ApiError): string {
    const label = (err.code && ledgerCodeLabel[err.code]) || '寫入被拒絕'
    const d = err.details ?? {}
    if (err.code === 'CASH_INSUFFICIENT') {
      return `${label}：${d.currency ?? ''} 差 ${dec(String(d.shortfall ?? ''))}，最早不足於 ${formatTaipei(String(d.earliest_at ?? ''))}。請對帳後補入金或調整生效時間，再當成新操作送出`
    }
    if (err.code === 'CASH_ORDER_AMBIGUOUS') {
      return `${label}：${formatTaipei(String(d.effective_at ?? ''))} 次序 ${d.effective_seq ?? ''}`
    }
    if (err.code === 'SETTLEMENT_EXISTS') return `${label}（待交割 #${d.settlement_id ?? '?'}），已重新載入清單`
    return `${label}：${err.message}`
  }

  // 統一處理寫入結果；回傳 true 表示已寫入（呼叫端清空表單）
  async function handle<T>(outcome: LedgerOutcome<T>, success: (data: T, replayed: boolean) => string): Promise<boolean> {
    switch (outcome.kind) {
      case 'ok':
        notice = `${success(outcome.data, outcome.replayed)}${outcome.replayed ? '（沿用原紀錄）' : ''}`
        pageError = ''
        await loadAll()
        return true
      case 'rejected':
        pageError = rejectionText(outcome.error)
        notice = ''
        if (['SETTLEMENT_EXISTS', 'VERSION_CONFLICT', 'SETTLEMENT_NOT_PENDING', 'CASH_ACCOUNT_EXISTS', 'NOT_FOUND'].includes(outcome.error.code ?? '')) {
          await loadAll()
        }
        return false
      case 'unconfirmed':
        opNotes = { ...opNotes, [outcome.op.key]: { text: describeUnconfirmed(outcome.reason, outcome.error), conflict: outcome.reason === 'conflict' } }
        pageError = `「${outcome.op.label}」${describeUnconfirmed(outcome.reason, outcome.error)}`
        return false
      case 'pending_exists':
        pageError = `這張表單有一筆未確認的操作（${outcome.op.label}），請先在上方用原內容重送`
        return false
      case 'superseded':
        // 實作審查第 1 輪 P2：表單內容保留，使用者看過最新資料後再按一次才建立新操作
        pageError = SUPERSEDED_MESSAGE
        notice = ''
        await loadAll()
        return false
      case 'gone':
        await loadAll()
        return false
      case 'storage_failed':
        pageError = '無法保存請求（瀏覽器儲存空間不可用），未送出'
        return false
      case 'unsupported':
        pageError = UNSUPPORTED_MESSAGE
        return false
    }
  }

  async function run<T>(input: { scope: string; label: string; path: string; body: Record<string, unknown> },
    success: (data: T, replayed: boolean) => string): Promise<boolean> {
    if (busy || !canWrite) return false
    busy = true
    pageError = ''
    try {
      return await handle(await ledgerOps.submit<T>({ portfolioID: pid, ...input }), success)
    } finally {
      busy = false
    }
  }

  async function resendOp(op: FrozenOp) {
    if (busy) return
    busy = true
    try {
      const out = await ledgerOps.resend<unknown>(op.key, op.portfolioID)
      if (out.kind === 'ok' || out.kind === 'rejected' || out.kind === 'gone') {
        const { [op.key]: _, ...rest } = opNotes
        opNotes = rest
      }
      await handle(out, () => `「${op.label}」已寫入`)
    } finally {
      busy = false
    }
  }

  async function discardOp(op: FrozenOp) {
    if (!confirm(`確定已在帳務頁核對完畢，要捨棄「${op.label}」？`)) return
    if (!confirm('再確認一次：捨棄後這筆請求不會再重送。')) return
    if (!(await ledgerOps.discard(op.key, op.portfolioID))) {
      pageError = `無法更新瀏覽器儲存（空間不足或儲存不可用），「${op.label}」沒有捨棄、仍列在上方；請稍後再試`
    }
  }

  function needTime(raw: string, name: string): string | null {
    const v = taipeiInputToRFC3339(raw)
    if (!v) pageError = `${name}格式不正確`
    return v
  }
  function needAmount(raw: string, name: string, allowNegative = false): string | null {
    const r = parseLedgerDecimal(raw, { allowNegative })
    if (!r.ok) {
      pageError = `${name}：${r.error}`
      return null
    }
    return r.value
  }

  async function openAccount() {
    const amount = needAmount(openForm.amount, '期初金額')
    const at = needTime(openForm.effectiveAt, '切點時間')
    if (!amount || !at) return
    const ok = await run<CashWriteResult>({
      scope: 'open-account', label: `開帳 ${dec(amount)}`, path: ledgerPaths.openAccount(),
      body: { amount, effective_at: at, reason: openForm.reason.trim(), evidence: openForm.evidence.trim() },
    }, (d) => `已開帳，期初 ${dec(d.event.amount)}${d.settlement_gaps?.length ? `；切點之後有 ${d.settlement_gaps.length} 筆成交缺待交割，請到下方缺口清單處理` : ''}`)
    if (ok) openForm = emptyOpen()
  }

  async function recordCash() {
    const correction = cashForm.type === 'CORRECTION'
    const amount = needAmount(cashForm.amount, '金額', correction)
    const at = needTime(cashForm.effectiveAt, '生效時間')
    if (!amount || !at) return
    const seq = Number(cashForm.seq || '0')
    if (!Number.isInteger(seq) || seq < 0) {
      pageError = '同時次序要是 0 以上的整數'
      return
    }
    const typeLabel = { DEPOSIT: '入金', WITHDRAWAL: '出金', CORRECTION: '差額更正' }[cashForm.type] ?? cashForm.type
    const ok = await run<CashWriteResult>({
      scope: 'cash-event', label: `${typeLabel} ${dec(amount)}`, path: ledgerPaths.cashEvent(),
      body: { event_type: cashForm.type, amount, effective_at: at, effective_seq: seq, reason: cashForm.reason.trim(), evidence: cashForm.evidence.trim() },
    }, (d) => `${typeLabel}已入帳（${dec(d.event.amount)}，生效 ${formatTaipei(d.event.effective_at)}）`)
    if (ok) cashForm = emptyCash()
  }

  function openConfirm(s: TradeSettlement) {
    confirmForm = { ...confirmForm, [s.id]: { effectiveAt: taipeiNowInput(), seq: '0', reason: '', evidence: '' } }
  }
  async function confirmSettlement(s: TradeSettlement) {
    const f = confirmForm[s.id]
    if (!f) return
    const at = needTime(f.effectiveAt, '交割時間')
    if (!at) return
    const seq = Number(f.seq || '0')
    const ok = await run<CashWriteResult>({
      scope: `confirm:${s.id}`, label: `交割確認 #${s.id} ${s.trade?.symbol ?? ''} ${dec(s.amount)}`, path: ledgerPaths.confirm(s.id),
      body: { expected_version: s.version, effective_at: at, effective_seq: seq, reason: f.reason.trim(), evidence: f.evidence.trim() },
    }, (d) => `已確認交割 #${s.id}（現金 ${dec(d.event.amount)}，生效 ${formatTaipei(d.event.effective_at)}）`)
    if (ok) confirmForm = without(confirmForm, s.id)
  }

  function openCancel(tradeID: number) {
    cancelForm = { ...cancelForm, [tradeID]: { reason: '' } }
  }
  async function cancelTrade(tradeID: number, label: string, settlementVersion: number) {
    const f = cancelForm[tradeID]
    if (!f || !f.reason.trim()) {
      pageError = '撤銷要填理由'
      return
    }
    const ok = await run<CancelTradeResult>({
      scope: `cancel:${tradeID}`, label: `撤銷 ${label}`, path: ledgerPaths.cancel(tradeID),
      body: { reason: f.reason.trim(), expected_settlement_version: settlementVersion },
    }, () => `已撤銷 ${label}`)
    if (ok) cancelForm = without(cancelForm, tradeID)
  }

  async function createSettlement(t: SettlementTrade, kind: '補建' | '期初待交割') {
    const date = (dateForm[t.id] ?? '').trim()
    if (!isDateInput(date)) {
      pageError = '預計交割日要是 YYYY-MM-DD'
      return
    }
    const ok = await run<CreateSettlementResult>({
      scope: `settle:${t.id}`, label: `${kind} #${t.id} ${t.symbol}`, path: ledgerPaths.createSettlement(t.id),
      body: { expected_settle_date: date },
    }, (d) => `已登錄待交割 #${d.settlement.id}（${d.settlement.direction === 'PAY' ? '待付' : '待收'} ${dec(d.settlement.amount)}，預計 ${d.settlement.expected_settle_date.slice(0, 10)}）`)
    if (ok) dateForm = { ...dateForm, [t.id]: '' }
  }

  function tradeLabel(t?: SettlementTrade | null): string {
    if (!t) return ''
    return `${t.symbol} ${t.event_type === 'BUY' ? '買' : '賣'} ${dec(t.shares)} @ ${dec(t.price)}`
  }
  function statusLabel(s: TradeSettlement): string {
    if (s.status === 'PENDING') return s.expected_settle_date.slice(0, 10) < taipeiToday() ? '逾期未交割' : '待交割'
    if (s.status === 'SETTLED') return s.cash_effective ? '已交割' : `已確認、待生效（${formatTaipei(s.cash_effective_at)}）`
    return '已撤銷'
  }
  const cashTypeLabel: Record<string, string> = {
    OPENING: '期初', DEPOSIT: '入金', WITHDRAWAL: '出金', CORRECTION: '更正', SETTLEMENT: '交割',
  }
</script>

<Layout>
  <div class="max-w-6xl mx-auto space-y-4" data-testid="ledger-page">
    <h1 class="text-white font-semibold">帳務</h1>
    {#if !supported}
      <p class="text-yellow-300 text-sm" data-testid="ledger-unsupported">{UNSUPPORTED_MESSAGE}；目前只提供讀取。</p>
    {/if}
    {#if pageError}<p class="text-rise text-sm" data-testid="ledger-error">{pageError}</p>{/if}
    {#if loadError}<p class="text-rise text-sm" data-testid="ledger-load-error">{loadError}</p>{/if}
    {#if notice}<p class="text-green-300 text-sm" data-testid="ledger-notice">{notice}</p>{/if}

    <div class="bg-panel border border-border rounded-xl p-4 flex gap-3 flex-wrap items-center">
      <select value={pid} on:change={changePortfolio} data-testid="ledger-portfolio"
        class="min-w-[220px] bg-surface border border-border rounded-lg px-3 py-2 text-white">
        {#each portfolios as p}<option value={p.id}>{p.name}{p.can_write ? '' : ' · READ'}</option>{/each}
      </select>
      <button class="px-3 py-2 border border-border rounded-lg text-muted" on:click={loadAll} disabled={loading}>重新載入</button>
      {#if selectedPortfolio && !selectedPortfolio.can_write}<span class="text-yellow-300 text-xs">唯讀 Portfolio</span>{/if}
    </div>

    {#if pendingOps.length > 0}
      <div class="bg-panel border border-yellow-700/60 rounded-xl p-4 space-y-2" data-testid="pending-ops">
        <h2 class="text-yellow-300 text-sm font-semibold">未確認的帳務操作</h2>
        <p class="text-xs text-muted">結果還沒確定：只能用原內容與原鍵重送；已寫入的會回原紀錄、⛔ 不會重複入帳。</p>
        {#each pendingOps as op (op.key)}
          <div class="border border-border rounded p-2 text-xs flex flex-wrap gap-2 items-center justify-between" data-testid="pending-op">
            <div>
              <p class="text-white">{op.label}</p>
              <p class="text-muted">建立 {formatTaipei(op.createdAt)} · {op.scope}</p>
              {#if opNotes[op.key]}<p class="text-yellow-200">{opNotes[op.key].text}</p>{/if}
            </div>
            <div class="flex gap-2">
              <button class="px-3 py-1 bg-indigo-600 rounded text-white disabled:opacity-50" data-testid="resend-op"
                disabled={busy || !supported} on:click={() => resendOp(op)}>用原內容重送</button>
              {#if opNotes[op.key]?.conflict}
                <button class="px-3 py-1 border border-rise text-rise rounded" data-testid="discard-op" on:click={() => discardOp(op)}>核對完畢、捨棄這筆</button>
              {/if}
            </div>
          </div>
        {/each}
      </div>
    {/if}

    <ValuationCard {valuation} error={valuationError} {loading} />

    <div class="grid lg:grid-cols-2 gap-4">
      <div class="bg-panel border border-border rounded-xl p-4 space-y-2" data-testid="cash-account">
        <h2 class="text-white text-sm font-semibold">現金帳（TWD）</h2>
        {#if initialized && account}
          <div class="grid grid-cols-2 gap-2 text-sm">
            <div><p class="text-muted text-xs">現在餘額</p><p class="text-white font-mono" data-testid="cash-balance">{dec(account.balance)}</p></div>
            <div><p class="text-muted text-xs">投影餘額（含預定）</p><p class="text-white font-mono">{dec(account.projected_balance)}</p></div>
            <div><p class="text-muted text-xs">預定事件</p><p class="text-white">{account.scheduled_count} 筆</p></div>
            <div><p class="text-muted text-xs">期初切點</p><p class="text-white">{formatTaipei(account.opening_effective_at)}</p></div>
            <div class="col-span-2"><p class="text-muted text-xs">讀取時間 · 版本</p><p class="text-white">{formatTaipei(account.as_of)} · v{account.version}</p></div>
          </div>
        {:else if !loading}
          <p class="text-muted text-xs" data-testid="not-initialized">現金帳未開帳。開帳後，切點之後的成交要填預計交割日並建立待交割。</p>
          <div class="grid grid-cols-2 gap-2">
            <input bind:value={openForm.amount} type="text" inputmode="decimal" placeholder="期初金額" data-testid="open-amount" class="bg-surface border border-border rounded px-2 py-2 text-white" />
            <input bind:value={openForm.effectiveAt} type="datetime-local" step="1" data-testid="open-at" class="bg-surface border border-border rounded px-2 py-2 text-white" />
            <input bind:value={openForm.reason} placeholder="來源（例如對帳單）" class="bg-surface border border-border rounded px-2 py-2 text-white" />
            <input bind:value={openForm.evidence} placeholder="憑證備註" class="bg-surface border border-border rounded px-2 py-2 text-white" />
          </div>
          <p class="text-xs text-muted">切點時間以台北時間輸入。切點前成交、切點後才交割的，開帳後在下方「期初待交割」登錄。</p>
          <button class="w-full bg-indigo-600 text-white rounded py-2 disabled:opacity-50" data-testid="open-account"
            disabled={busy || !canWrite || pendingScopes.has('open-account')} on:click={openAccount}>開帳</button>
        {/if}
      </div>

      <div class="bg-panel border border-border rounded-xl p-4 space-y-2">
        <h2 class="text-white text-sm font-semibold">入金／出金／差額更正</h2>
        <div class="grid grid-cols-2 gap-2">
          <select bind:value={cashForm.type} data-testid="cash-type" class="bg-surface border border-border rounded px-2 py-2 text-white">
            <option value="DEPOSIT">入金</option><option value="WITHDRAWAL">出金</option><option value="CORRECTION">差額更正（可負數）</option>
          </select>
          <input bind:value={cashForm.amount} type="text" inputmode="decimal" placeholder="金額" data-testid="cash-amount" class="bg-surface border border-border rounded px-2 py-2 text-white" />
          <input bind:value={cashForm.effectiveAt} type="datetime-local" step="1" data-testid="cash-at" class="bg-surface border border-border rounded px-2 py-2 text-white" />
          <input bind:value={cashForm.seq} type="text" inputmode="numeric" placeholder="同時次序" class="bg-surface border border-border rounded px-2 py-2 text-white" />
          <input bind:value={cashForm.reason} placeholder="理由" class="bg-surface border border-border rounded px-2 py-2 text-white" />
          <input bind:value={cashForm.evidence} placeholder="憑證備註" class="bg-surface border border-border rounded px-2 py-2 text-white" />
        </div>
        <button class="w-full bg-indigo-600 text-white rounded py-2 disabled:opacity-50" data-testid="save-cash"
          disabled={busy || !canWrite || !initialized || pendingScopes.has('cash-event')} on:click={recordCash}>送出</button>
        {#if pendingScopes.has('cash-event')}<p class="text-yellow-300 text-xs">有一筆未確認的入出金，請先在上方用原內容重送。</p>{/if}
      </div>
    </div>

    <div class="bg-panel border border-border rounded-xl p-4 space-y-2" data-testid="settlements">
      <h2 class="text-white text-sm font-semibold">待交割</h2>
      {#if settlements.length === 0}<p class="text-muted text-xs">沒有待交割紀錄。</p>{/if}
      {#each settlements as s (s.id)}
        <div class="border border-border rounded p-2 text-xs space-y-2" data-testid="settlement-row">
          <div class="flex flex-wrap gap-3 justify-between">
            <span class="text-white">#{s.id} {tradeLabel(s.trade)} · {s.direction === 'PAY' ? '待付' : '待收'} {dec(s.amount)} · 預計 {s.expected_settle_date.slice(0, 10)}</span>
            <span class={s.status === 'PENDING' && statusLabel(s) === '逾期未交割' ? 'text-rise' : 'text-muted'} data-testid="settlement-status">{statusLabel(s)}</span>
          </div>
          {#if s.status === 'PENDING'}
            <div class="flex gap-2">
              <button class="px-2 py-1 border border-border rounded text-white disabled:opacity-50" disabled={!canWrite} data-testid="open-confirm" on:click={() => openConfirm(s)}>交割確認</button>
              <button class="px-2 py-1 border border-border rounded text-rise disabled:opacity-50" disabled={!canWrite} data-testid="open-cancel" on:click={() => openCancel(s.trade_event_id)}>撤銷成交</button>
            </div>
            {#if confirmForm[s.id]}
              <div class="grid grid-cols-2 md:grid-cols-5 gap-2">
                <input bind:value={confirmForm[s.id].effectiveAt} type="datetime-local" step="1" data-testid="confirm-at" class="bg-surface border border-border rounded px-2 py-1 text-white" />
                <input bind:value={confirmForm[s.id].seq} type="text" inputmode="numeric" placeholder="同時次序" class="bg-surface border border-border rounded px-2 py-1 text-white" />
                <input bind:value={confirmForm[s.id].reason} placeholder="來源備註" class="bg-surface border border-border rounded px-2 py-1 text-white" />
                <input bind:value={confirmForm[s.id].evidence} placeholder="憑證" class="bg-surface border border-border rounded px-2 py-1 text-white" />
                <button class="bg-indigo-600 text-white rounded px-2 py-1 disabled:opacity-50" data-testid="confirm-settlement"
                  disabled={busy || pendingScopes.has(`confirm:${s.id}`)} on:click={() => confirmSettlement(s)}>確認</button>
              </div>
            {/if}
            {#if cancelForm[s.trade_event_id]}
              <div class="flex gap-2">
                <input bind:value={cancelForm[s.trade_event_id].reason} placeholder="必填：撤銷理由" data-testid="cancel-reason" class="flex-1 bg-surface border border-border rounded px-2 py-1 text-white" />
                <button class="border border-rise text-rise rounded px-2 py-1 disabled:opacity-50" data-testid="cancel-trade"
                  disabled={busy || pendingScopes.has(`cancel:${s.trade_event_id}`)} on:click={() => cancelTrade(s.trade_event_id, tradeLabel(s.trade), s.version)}>確定撤銷</button>
              </div>
            {/if}
          {/if}
        </div>
      {/each}
    </div>

    <div class="grid lg:grid-cols-2 gap-4">
      <div class="bg-panel border border-border rounded-xl p-4 space-y-2" data-testid="gaps">
        <h2 class="text-white text-sm font-semibold">缺口（切點之後、缺待交割的成交）</h2>
        {#if gaps.length === 0}<p class="text-muted text-xs">沒有缺口。</p>{/if}
        {#each gaps as t (t.id)}
          <div class="border border-border rounded p-2 text-xs space-y-2" data-testid="gap-row">
            <p class="text-white">#{t.id} {tradeLabel(t)} · {t.direction === 'PAY' ? '應付' : '應收'} {dec(t.amount)} · {formatTaipei(t.occurred_at)}</p>
            <div class="flex gap-2">
              <input bind:value={dateForm[t.id]} placeholder="預計交割日 YYYY-MM-DD" data-testid="gap-date" class="flex-1 bg-surface border border-border rounded px-2 py-1 text-white" />
              <button class="border border-border rounded px-2 py-1 text-white disabled:opacity-50" data-testid="gap-create"
                disabled={busy || !canWrite || pendingScopes.has(`settle:${t.id}`)} on:click={() => createSettlement(t, '補建')}>補建待交割</button>
              <button class="border border-border rounded px-2 py-1 text-rise disabled:opacity-50" disabled={!canWrite} on:click={() => openCancel(t.id)}>撤銷</button>
            </div>
            {#if cancelForm[t.id]}
              <div class="flex gap-2">
                <input bind:value={cancelForm[t.id].reason} placeholder="必填：撤銷理由" class="flex-1 bg-surface border border-border rounded px-2 py-1 text-white" />
                <button class="border border-rise text-rise rounded px-2 py-1 disabled:opacity-50" data-testid="gap-cancel"
                  disabled={busy || pendingScopes.has(`cancel:${t.id}`)} on:click={() => cancelTrade(t.id, tradeLabel(t), 0)}>確定撤銷</button>
              </div>
            {/if}
          </div>
        {/each}
      </div>

      <div class="bg-panel border border-border rounded-xl p-4 space-y-2" data-testid="opening">
        <h2 class="text-white text-sm font-semibold">期初待交割（切點前成交、切點後才交割）</h2>
        {#if !initialized}
          <p class="text-muted text-xs">開帳後才能登錄。</p>
        {:else}
          <p class="text-muted text-xs">切點 {formatTaipei(cutoff)}；列出切點之前、尚無待交割紀錄的成交。持股已含這些成交，登錄只建待交割、⛔ 不新增持股事件。</p>
          <div class="flex gap-2">
            <input bind:value={candidateFilter.symbol} placeholder="標的" class="w-28 bg-surface border border-border rounded px-2 py-1 text-white text-xs" />
            <input bind:value={candidateFilter.from} placeholder="自 YYYY-MM-DD" class="w-36 bg-surface border border-border rounded px-2 py-1 text-white text-xs" />
            <button class="border border-border rounded px-2 py-1 text-muted text-xs" on:click={loadAll}>篩選</button>
          </div>
          {#each candidates as t (t.id)}
            <div class="border border-border rounded p-2 text-xs flex flex-wrap gap-2 items-center" data-testid="candidate-row">
              <span class="text-white flex-1">#{t.id} {tradeLabel(t)} · {t.direction === 'PAY' ? '待付' : '待收'} {dec(t.amount)} · {formatTaipei(t.occurred_at)}</span>
              <input bind:value={dateForm[t.id]} placeholder="預計交割日" data-testid="candidate-date" class="w-32 bg-surface border border-border rounded px-2 py-1 text-white" />
              <button class="border border-border rounded px-2 py-1 text-white disabled:opacity-50" data-testid="candidate-create"
                disabled={busy || !canWrite || pendingScopes.has(`settle:${t.id}`)} on:click={() => createSettlement(t, '期初待交割')}>登錄</button>
            </div>
          {/each}
        {/if}
      </div>
    </div>

    <div class="bg-panel border border-border rounded-xl p-4" data-testid="cash-events">
      <h2 class="text-white text-sm font-semibold mb-2">現金明細（最近 50 筆）</h2>
      {#each events as e (e.id)}
        <div class="border-b border-border py-1 text-xs flex flex-wrap gap-3 justify-between" data-testid="cash-event-row">
          <span class="text-white">{cashTypeLabel[e.event_type] ?? e.event_type} {dec(e.amount)}{#if e.settlement_id} · 待交割 #{e.settlement_id}{/if}</span>
          <span class="text-muted">{e.reason}</span>
          <span class={e.scheduled ? 'text-yellow-300' : 'text-muted'}>{formatTaipei(e.effective_at)}{e.scheduled ? '（預定）' : ''}</span>
        </div>
      {/each}
    </div>
  </div>
</Layout>
