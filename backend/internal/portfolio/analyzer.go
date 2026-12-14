package portfolio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/trading/backend/internal/analysis"
	"github.com/trading/backend/internal/store"
)

const (
	StateFlat = "FLAT"
	StateLong = "LONG"

	ActionEnter      = "ENTER"
	ActionEnterSmall = "ENTER_SMALL"
	ActionWait       = "WAIT"
	ActionAvoid      = "AVOID"
	ActionHold       = "HOLD"
	ActionAdd        = "ADD"
	ActionReduce     = "REDUCE"
	ActionTakeProfit = "TAKE_PROFIT"
	ActionExitStop   = "EXIT_STOP"

	defaultTimeframe = "1d"
)

type Config struct {
	MaxPositionValue         float64       `json:"max_position_value"`
	MaxRiskAmount            float64       `json:"max_risk_amount"`
	AddOnRatio               float64       `json:"add_on_ratio"`
	MinRiskRewardRatio       float64       `json:"min_risk_reward_ratio"`
	BreakoutTargetRR         float64       `json:"breakout_target_risk_reward_ratio"`
	TakeProfitReductionRatio float64       `json:"take_profit_reduction_ratio"`
	SRReuseMaxAge            time.Duration `json:"-"`
}

func DefaultConfig() Config {
	return Config{
		MaxPositionValue: 200000, MaxRiskAmount: 10000, AddOnRatio: 0.25,
		MinRiskRewardRatio: 1.5, BreakoutTargetRR: 2, TakeProfitReductionRatio: 0.5,
		SRReuseMaxAge: 24 * time.Hour,
	}
}

type Analyzer struct {
	positions  store.PositionRepo
	srProvider srAnalysisProvider
	config     Config
	now        func() time.Time
}

type srAnalysisProvider interface {
	Analyze(ctx context.Context, symbol string, opts analysis.SRAnalysisOptions) (*analysis.SRAnalysisResult, error)
}

// NewAnalyzer：candles 給 SR 快照的重用判斷用（T-089 D1：只在快照是目前最新那根日 K 時重用）。
func NewAnalyzer(client *analysis.Client, positions store.PositionRepo, srZoneRepo store.SRZoneRepo, candles analysis.LatestCandleReader, config Config) *Analyzer {
	// 逐欄位補預設：任何一項風險/部位參數缺漏或 <= 0 都會讓部位計算靜默失效
	// （例如 MaxRiskAmount=0 會讓 riskShares=0、永遠 target 0），所以每項各自回退。
	d := DefaultConfig()
	if config.MaxPositionValue <= 0 {
		config.MaxPositionValue = d.MaxPositionValue
	}
	if config.MaxRiskAmount <= 0 {
		config.MaxRiskAmount = d.MaxRiskAmount
	}
	if config.AddOnRatio <= 0 {
		config.AddOnRatio = d.AddOnRatio
	}
	if config.MinRiskRewardRatio <= 0 {
		config.MinRiskRewardRatio = d.MinRiskRewardRatio
	}
	if config.BreakoutTargetRR <= 0 {
		config.BreakoutTargetRR = d.BreakoutTargetRR
	}
	if config.TakeProfitReductionRatio <= 0 {
		config.TakeProfitReductionRatio = d.TakeProfitReductionRatio
	}
	if config.SRReuseMaxAge <= 0 {
		config.SRReuseMaxAge = d.SRReuseMaxAge
	}
	return &Analyzer{
		positions: positions,
		srProvider: analysis.NewSRAnalysisProvider(
			client, srZoneRepo, candles, config.SRReuseMaxAge,
		),
		config: config,
		now:    time.Now,
	}
}

type AnalyzeOptions struct {
	Timeframe    string
	Limit        int
	ForceRefresh bool
	PortfolioID  uint64
}

type AnalyzeResult struct {
	Analysis *store.PositionAnalysis `json:"analysis"`
	SR       *store.SRZoneAnalysis   `json:"sr_zone_analysis"`
	Zones    []store.SRZone          `json:"zones"`
}

func (a *Analyzer) Analyze(ctx context.Context, symbol string, opts AnalyzeOptions) (*AnalyzeResult, error) {
	portfolioID := opts.PortfolioID
	if portfolioID == 0 {
		return nil, store.ErrPortfolioRequired
	}
	position, err := a.positions.Get(ctx, portfolioID, symbol)
	if errors.Is(err, sql.ErrNoRows) {
		position = &store.Position{PortfolioID: portfolioID, Symbol: symbol}
	} else if err != nil {
		return nil, err
	}
	if opts.Timeframe == "" {
		opts.Timeframe = defaultTimeframe
	}
	if opts.Limit == 0 {
		opts.Limit = 250
	}

	srResult, err := a.srProvider.Analyze(ctx, symbol, analysis.SRAnalysisOptions{
		Timeframe: opts.Timeframe, Limit: opts.Limit, ForceRefresh: opts.ForceRefresh,
	})
	if err != nil {
		return nil, err
	}
	snapshot, err := a.buildSnapshot(position, srResult.Analysis, srResult.Zones)
	if err != nil {
		return nil, err
	}
	id, err := a.positions.CreateAnalysis(ctx, snapshot)
	if err != nil {
		return nil, fmt.Errorf("create position analysis: %w", err)
	}
	saved, err := a.positions.GetAnalysis(ctx, portfolioID, id)
	if err != nil {
		snapshot.ID = id
		snapshot.CreatedAt = a.currentTime()
		saved = snapshot
	}
	return &AnalyzeResult{Analysis: saved, SR: srResult.Analysis, Zones: srResult.Zones}, nil
}

func (a *Analyzer) buildSnapshot(position *store.Position, sr *store.SRZoneAnalysis, zones []store.SRZone) (*store.PositionAnalysis, error) {
	if position.PortfolioID == 0 {
		return nil, store.ErrPortfolioRequired
	}
	// 持股帳是 decimal（T-098）；分析是估算，照舊用 float64（使用者 2026-12-07 裁決⛔ 不改分析）。
	pos := struct{ Shares, AvgCost, RealizedPnL float64 }{
		position.Shares.InexactFloat64(), position.AvgCost.InexactFloat64(), position.RealizedPnL.InexactFloat64(),
	}
	current := sr.CurrentPrice
	state := StateFlat
	if pos.Shares > 0 {
		state = StateLong
	}
	unrealized, unrealizedPct := 0.0, 0.0
	if state == StateLong {
		unrealized = (current - pos.AvgCost) * pos.Shares
		if pos.AvgCost > 0 {
			unrealizedPct = (current - pos.AvgCost) / pos.AvgCost
		}
	}

	support := pickSupportZone(zones, current)
	brokenSupport := pickBrokenSupport(zones, current)
	resistance := pickResistanceZone(zones, current)
	srDecision := parseDecision(sr.DecisionSummary)
	srAction := srDecision.MarketAction

	var stop, takeProfit, riskAmount, rewardAmount, rr store.NullFloat64
	fullTarget := 0.0
	perShareRisk := 0.0
	if support != nil && current > support.PriceLow {
		stop = store.NewNullFloat64(support.PriceLow)
		perShareRisk = current - support.PriceLow
		capitalShares := math.Floor(a.config.MaxPositionValue / current)
		riskShares := math.Floor(a.config.MaxRiskAmount / perShareRisk)
		fullTarget = math.Max(0, math.Min(capitalShares, riskShares))
	}
	takeProfitSource := ""
	if resistance != nil && resistance.PriceLow > current {
		takeProfit = store.NewNullFloat64(resistance.PriceLow)
		takeProfitSource = "RESISTANCE_ZONE"
	} else if stop.Valid {
		takeProfit = store.NewNullFloat64(current + (current-stop.Float64)*a.config.BreakoutTargetRR)
		takeProfitSource = "BREAKOUT_R_MULTIPLE"
	}
	if stop.Valid && takeProfit.Valid && current > stop.Float64 {
		rr = store.NewNullFloat64((takeProfit.Float64 - current) / (current - stop.Float64))
	}

	action, label, target := ActionWait, "等待", 0.0
	reasons := []string{fmt.Sprintf("以 %.2f 的最新收盤價與 SR Zone v2 快照評估。", current)}
	triggers := []string{}
	invalidations := []string{}
	canIncrease := stop.Valid && rr.Valid && rr.Float64 >= a.config.MinRiskRewardRatio
	if state == StateFlat {
		switch {
		case srAction == "Avoid":
			action, label = ActionAvoid, "避開"
		case srAction == "Buy" && canIncrease:
			action, label, target = ActionEnter, "建立部位", fullTarget
		case srAction == "BuySmall" && canIncrease:
			action, label, target = ActionEnterSmall, "小量建立", math.Floor(fullTarget*0.5)
		default:
			action, label = ActionWait, "等待"
			if !stop.Valid {
				reasons = append(reasons, "沒有有效支撐，無法量化停損風險。")
			} else if !rr.Valid || rr.Float64 < a.config.MinRiskRewardRatio {
				reasons = append(reasons, "風險報酬比未達進場門檻。")
			}
		}
	} else {
		broken := brokenSupport != nil
		switch {
		case broken:
			action, label, target = ActionExitStop, "停損出場", 0
		case srDecision.PositionAction == "EXIT":
			action, label, target = ActionExitStop, "出場", 0
		case srDecision.PositionAction == "REDUCE_ON_BREAKDOWN":
			action, label = ActionReduce, "跌破減碼"
			target = math.Floor(pos.Shares * 0.5)
		case srDecision.PositionAction == "REDUCE":
			action, label = ActionReduce, "減碼"
			target = math.Floor(pos.Shares * 0.5)
		case resistance != nil && near(current, resistance.PriceLow, 0.02) && resistance.TradingScore >= 60:
			action, label = ActionTakeProfit, "停利減碼"
			target = math.Floor(pos.Shares * (1 - a.config.TakeProfitReductionRatio))
		case !stop.Valid:
			action, label = ActionReduce, "降低風險"
			target = math.Floor(pos.Shares * 0.5)
			reasons = append(reasons, "沒有有效支撐，無法量化停損風險。")
		case srDecision.Legacy && srAction == "Avoid":
			action, label = ActionReduce, "減碼"
			target = math.Floor(pos.Shares * 0.5)
		case srDecision.Legacy && srAction == "Buy" && canIncrease:
			target = fullTarget
			if target > pos.Shares {
				target = math.Min(target, pos.Shares+math.Floor(fullTarget*a.config.AddOnRatio))
			}
			action, label = actionForDelta(target-pos.Shares, ActionHold, "繼續持有")
		case srDecision.Legacy && srAction == "BuySmall" && canIncrease:
			target = math.Floor(fullTarget * 0.5)
			if target > pos.Shares {
				target = math.Min(target, pos.Shares+math.Floor(fullTarget*a.config.AddOnRatio))
			}
			action, label = actionForDelta(target-pos.Shares, ActionHold, "繼續持有")
		default:
			target = pos.Shares
			if fullTarget > 0 && target > fullTarget {
				target = fullTarget
				action, label = ActionReduce, "降至風險上限"
			} else {
				action, label = ActionHold, holdLabel(srDecision.Condition)
			}
		}
	}
	target = math.Max(0, math.Floor(target))
	delta := target - pos.Shares
	side := "NONE"
	if delta > 0 {
		side = "BUY"
	} else if delta < 0 {
		side = "SELL"
	}
	if stop.Valid {
		riskAmount = store.NewNullFloat64(math.Max(0, (current-stop.Float64)*target))
	}
	if takeProfit.Valid {
		rewardAmount = store.NewNullFloat64(math.Max(0, (takeProfit.Float64-current)*target))
	}
	marketRR := nullableFloat(rr)
	positionRR := nullableFloat(store.NullFloat64{})
	if state == StateLong && takeProfit.Valid && stop.Valid && pos.AvgCost > stop.Float64 {
		positionRR = (takeProfit.Float64 - pos.AvgCost) / (pos.AvgCost - stop.Float64)
	}
	conditionInvalidation := nullableFloat(store.NullFloat64{})
	if srDecision.Condition.InvalidationPrice != nil {
		conditionInvalidation = *srDecision.Condition.InvalidationPrice
	}
	defensePrice := nullableFloat(stop)
	if srDecision.Condition.InvalidationPrice != nil {
		defensePrice = *srDecision.Condition.InvalidationPrice
	}
	recoveryPrice := nullableFloat(store.NullFloat64{})
	if srDecision.Condition.RecoveryPrice != nil {
		recoveryPrice = *srDecision.Condition.RecoveryPrice
	}
	structuralStop := nullableFloat(stop)
	excessShares := 0.0
	if fullTarget > 0 {
		excessShares = math.Max(0, pos.Shares-fullTarget)
	}
	realizedDelta := 0.0
	if delta < 0 {
		realizedDelta = (current - pos.AvgCost) * math.Abs(delta)
	}
	unrealizedAfter := 0.0
	if state == StateLong {
		heldShares := math.Min(target, pos.Shares)
		unrealizedAfter = (current - pos.AvgCost) * heldShares
	}
	if stop.Valid {
		invalidations = append(invalidations, fmt.Sprintf("收盤跌破 %.2f", stop.Float64))
	}
	if srDecision.Condition.RecoveryPrice != nil {
		triggers = append(triggers, fmt.Sprintf("收盤站回 %.2f 並維持，條件式持有轉強", *srDecision.Condition.RecoveryPrice))
	}
	if takeProfit.Valid {
		triggers = append(triggers, fmt.Sprintf("價格接近或突破 %.2f", takeProfit.Float64))
	}
	reasons = append(reasons, fmt.Sprintf("SR 決策為 %s；目前 %.0f 股，目標 %.0f 股。", srAction, pos.Shares, target))

	mode := "FLAT_ENTRY"
	if state == StateLong {
		mode = "LONG_POSITION"
	}
	positionRRSource := "UNAVAILABLE"
	if positionRR != nil {
		positionRRSource = "POSITION_AVG_COST"
	}
	entryDecisionState, entryDecisionLabel := action, label
	entryApplicable := state == StateFlat
	if !entryApplicable {
		entryDecisionState, entryDecisionLabel = "NOT_APPLICABLE", "不適用"
	}
	positionDecisionState, positionDecisionLabel := action, label
	positionApplicable := state == StateLong
	if !positionApplicable {
		positionDecisionState, positionDecisionLabel = "NOT_APPLICABLE", "不適用"
	} else if action == ActionHold && holdLabel(srDecision.Condition) == "條件式持有" {
		positionDecisionState, positionDecisionLabel = "CONDITIONAL_HOLD", "條件式持有"
	}

	configJSON, _ := json.Marshal(a.config)
	reasonJSON, _ := json.Marshal(reasons)
	triggerJSON, _ := json.Marshal(triggers)
	invalidationJSON, _ := json.Marshal(invalidations)
	evidenceJSON, _ := json.Marshal(map[string]any{
		"sr_decision_action": srAction,
		"support_zone":       zoneDetail(support),
		"resistance_zone":    zoneDetail(resistance),
		"take_profit_source": takeProfitSource,
		"decision_context": map[string]any{
			"mode":                mode,
			"has_position":        state == StateLong,
			"position_state":      state,
			"shares":              pos.Shares,
			"avg_cost":            pos.AvgCost,
			"current_price":       current,
			"sr_zone_analysis_id": sr.ID,
			// T-089 D2：計畫的來源（只加鍵、⛔ 不改既有鍵）。timeframe 是 SR 快照的 timeframe，
			// market_data_at 是 SR 快照的 analyzed_at（最後一根 K 棒的時間＝行情日期）；回查快照（可能被刪）之前先看這兩個鍵。
			"timeframe":      sr.Timeframe,
			"market_data_at": sr.AnalyzedAt,
		},
		"entry_decision": map[string]any{
			"applicable":        entryApplicable,
			"state":             entryDecisionState,
			"label":             entryDecisionLabel,
			"target_shares":     target,
			"entry_price":       current,
			"stop_loss_price":   nullableFloat(stop),
			"take_profit_price": nullableFloat(takeProfit),
			"market_rr":         marketRR,
			"reason_codes":      entryReasonCodes(entryApplicable, action, srAction, stop, rr, a.config.MinRiskRewardRatio),
		},
		"position_decision": map[string]any{
			"applicable":         positionApplicable,
			"state":              positionDecisionState,
			"label":              positionDecisionLabel,
			"target_shares":      target,
			"adjustment_shares":  delta,
			"defense_price":      defensePrice,
			"structural_stop":    structuralStop,
			"position_rr":        positionRR,
			"position_rr_source": positionRRSource,
			"reason_codes":       positionReasonCodes(positionApplicable, action, srDecision.Condition, brokenSupport, stop, positionRR),
		},
		"position_action_condition": map[string]any{
			"state":              srDecision.Condition.State,
			"invalidation_price": conditionInvalidation,
			"recovery_price":     recoveryPrice,
			"reason_codes":       srDecision.Condition.ReasonCodes,
		},
		"risk_sizing": map[string]any{
			"risk_budget":    a.config.MaxRiskAmount,
			"per_share_risk": nullablePositive(perShareRisk),
			"max_shares":     fullTarget,
			"excess_shares":  excessShares,
		},
		"stops": map[string]any{
			"defense_price":   defensePrice,
			"structural_stop": structuralStop,
		},
		"rr": map[string]any{
			"market_rr":   marketRR,
			"position_rr": positionRR,
		},
		"pnl_impact": map[string]any{
			"realized_delta":    realizedDelta,
			"unrealized_before": unrealized,
			"unrealized_after":  unrealizedAfter,
		},
	})
	return &store.PositionAnalysis{
		PortfolioID: position.PortfolioID, Symbol: position.Symbol, PositionState: state, PositionVersion: position.Version,
		Shares: pos.Shares, AvgCost: pos.AvgCost, RealizedPnL: pos.RealizedPnL,
		AnalyzedAt: sr.AnalyzedAt, CurrentPrice: current,
		SRZoneAnalysisID: store.NewNullInt64(int64(sr.ID)), Action: action, ActionLabel: label,
		TargetShares: target, AdjustmentShares: delta, AdjustmentSide: side,
		AdjustmentAmount: math.Abs(delta) * current, EntryPrice: store.NewNullFloat64(current),
		StopLossPrice: stop, TakeProfitPrice: takeProfit, RiskAmount: riskAmount,
		ExpectedRewardAmount: rewardAmount, RiskRewardRatio: rr,
		UnrealizedPnL: unrealized, UnrealizedPnLPct: unrealizedPct,
		ConfigJSON: store.RawJSON(configJSON), Reason: store.RawJSON(reasonJSON),
		Evidence: store.RawJSON(evidenceJSON), TriggerConditions: store.RawJSON(triggerJSON),
		InvalidationConditions: store.RawJSON(invalidationJSON), RuleVersion: "position_sr_zone_v1",
	}, nil
}

func actionForDelta(delta float64, zeroAction, zeroLabel string) (string, string) {
	if delta > 0 {
		return ActionAdd, "加碼"
	}
	if delta < 0 {
		return ActionReduce, "減碼"
	}
	return zeroAction, zeroLabel
}

func entryReasonCodes(applicable bool, action, srAction string, stop, rr store.NullFloat64, minRR float64) []string {
	if !applicable {
		return []string{"POSITION_HELD_ENTRY_NOT_APPLICABLE"}
	}
	switch action {
	case ActionEnter, ActionEnterSmall:
		return []string{"ENTRY_ALLOWED_BY_SR", "RISK_SIZING_AVAILABLE"}
	case ActionAvoid:
		return []string{"SR_MARKET_ACTION_AVOID"}
	case ActionWait:
		if !stop.Valid {
			return []string{"NO_VALID_SUPPORT_STOP"}
		}
		if !rr.Valid || rr.Float64 < minRR {
			return []string{"ENTRY_RR_INSUFFICIENT"}
		}
		return []string{"ENTRY_WAIT"}
	default:
		return []string{"SR_ACTION_" + srAction}
	}
}

func positionReasonCodes(
	applicable bool,
	action string,
	condition positionActionCondition,
	brokenSupport *store.SRZone,
	stop store.NullFloat64,
	positionRR any,
) []string {
	if !applicable {
		return []string{"NO_POSITION"}
	}
	if brokenSupport != nil {
		return []string{"BROKEN_SUPPORT"}
	}
	if len(condition.ReasonCodes) > 0 {
		return condition.ReasonCodes
	}
	switch action {
	case ActionExitStop:
		return []string{"POSITION_EXIT"}
	case ActionReduce:
		return []string{"POSITION_REDUCE"}
	case ActionTakeProfit:
		return []string{"POSITION_TAKE_PROFIT"}
	case ActionAdd:
		return []string{"POSITION_ADD_ALLOWED"}
	case ActionHold:
		if !stop.Valid {
			return []string{"POSITION_HOLD_NO_STRUCTURAL_STOP"}
		}
		if positionRR == nil {
			return []string{"POSITION_RR_UNAVAILABLE"}
		}
		return []string{"POSITION_HOLD"}
	default:
		return []string{"POSITION_" + action}
	}
}

func pickSupportZone(zones []store.SRZone, current float64) *store.SRZone {
	candidates := make([]store.SRZone, 0)
	for _, z := range zones {
		if effectiveRole(z) != "SUPPORT" || z.PriceLow > current || z.Status == "BROKEN" {
			continue
		}
		candidates = append(candidates, z)
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].PriceHigh == candidates[j].PriceHigh {
			return candidates[i].TradingScore > candidates[j].TradingScore
		}
		return candidates[i].PriceHigh > candidates[j].PriceHigh
	})
	if len(candidates) == 0 {
		return nil
	}
	return &candidates[0]
}

func pickResistanceZone(zones []store.SRZone, current float64) *store.SRZone {
	candidates := make([]store.SRZone, 0)
	for _, z := range zones {
		if effectiveRole(z) == "RESISTANCE" && z.PriceHigh >= current && z.Status != "BROKEN" {
			candidates = append(candidates, z)
		}
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].PriceLow < candidates[j].PriceLow })
	if len(candidates) == 0 {
		return nil
	}
	return &candidates[0]
}

func pickBrokenSupport(zones []store.SRZone, current float64) *store.SRZone {
	var belowOrAt, all []store.SRZone
	for _, z := range zones {
		if effectiveRole(z) != "SUPPORT" {
			continue
		}
		all = append(all, z)
		if z.PriceLow <= current {
			belowOrAt = append(belowOrAt, z)
		}
	}
	// 現價（含）以下的支撐才是多單的保護。有這種支撐時，只有它被標記為 BROKEN
	// 才算跌破停損；上方的支撐不能拿來當停損依據，否則現價下方明明有有效支撐時，
	// 會被上方支撐帶誤判成「跌破」而全數出場。
	if len(belowOrAt) > 0 {
		sort.Slice(belowOrAt, func(i, j int) bool {
			return distanceToZone(belowOrAt[i], current) < distanceToZone(belowOrAt[j], current)
		})
		if belowOrAt[0].Status == "BROKEN" {
			return &belowOrAt[0]
		}
		return nil
	}
	// 現價已跌破所有支撐帶（連最靠近的支撐都在上方）→ 結構性跌破，出場。
	if len(all) > 0 {
		sort.Slice(all, func(i, j int) bool {
			return distanceToZone(all[i], current) < distanceToZone(all[j], current)
		})
		return &all[0]
	}
	return nil
}

func distanceToZone(zone store.SRZone, price float64) float64 {
	if price < zone.PriceLow {
		return zone.PriceLow - price
	}
	if price > zone.PriceHigh {
		return price - zone.PriceHigh
	}
	return 0
}

func effectiveRole(z store.SRZone) string {
	if z.ResolvedRole.Valid && z.ResolvedRole.String != "" {
		return z.ResolvedRole.String
	}
	return z.Role
}

func near(current, target, pct float64) bool {
	return target > 0 && math.Abs(current-target)/target <= pct
}

func decisionAction(raw store.RawJSON) string {
	return parseDecision(raw).MarketAction
}

type srDecision struct {
	MarketAction   string
	PositionAction string
	Condition      positionActionCondition
	Legacy         bool
}

type positionActionCondition struct {
	State             string
	InvalidationPrice *float64
	RecoveryPrice     *float64
	ReasonCodes       []string
}

func parseDecision(raw store.RawJSON) srDecision {
	var payload struct {
		Action         string `json:"action"`
		MarketAction   string `json:"market_action"`
		PositionAction string `json:"position_action"`
		Condition      struct {
			State             string   `json:"state"`
			InvalidationPrice *float64 `json:"invalidation_price"`
			RecoveryPrice     *float64 `json:"recovery_price"`
			ReasonCodes       []string `json:"reason_codes"`
		} `json:"position_action_condition"`
	}
	_ = json.Unmarshal([]byte(raw), &payload)
	condition := positionActionCondition{
		State:             payload.Condition.State,
		InvalidationPrice: payload.Condition.InvalidationPrice,
		RecoveryPrice:     payload.Condition.RecoveryPrice,
		ReasonCodes:       payload.Condition.ReasonCodes,
	}
	if payload.MarketAction != "" {
		return srDecision{
			MarketAction:   normalizeMarketAction(payload.MarketAction),
			PositionAction: payload.PositionAction,
			Condition:      condition,
		}
	}
	return srDecision{
		MarketAction:   normalizeMarketAction(payload.Action),
		PositionAction: payload.PositionAction,
		Condition:      condition,
		Legacy:         true,
	}
}

func normalizeMarketAction(action string) string {
	switch action {
	case "BUY":
		return "Buy"
	case "BUY_SMALL":
		return "BuySmall"
	case "WATCH":
		return "Hold"
	case "AVOID":
		return "Avoid"
	default:
		return action
	}
}

func zoneDetail(z *store.SRZone) any {
	if z == nil {
		return nil
	}
	return map[string]any{
		"id": z.ID, "price_low": z.PriceLow, "price_high": z.PriceHigh,
		"role": effectiveRole(*z), "tier": z.Tier, "confidence": z.Confidence,
		"trading_score": z.TradingScore, "status": z.Status,
	}
}

func holdLabel(condition positionActionCondition) string {
	if condition.InvalidationPrice != nil || condition.RecoveryPrice != nil || len(condition.ReasonCodes) > 0 {
		return "條件式持有"
	}
	return "繼續持有"
}

func nullableFloat(v store.NullFloat64) any {
	if !v.Valid {
		return nil
	}
	return v.Float64
}

func nullablePositive(v float64) any {
	if v <= 0 {
		return nil
	}
	return v
}

func (a *Analyzer) currentTime() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}
