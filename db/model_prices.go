package db

import "strings"

// modelPrice is a reference rate per 1M tokens (USD, same table as the UI's
// web/src/lib/model-prices.ts). It is only a fallback when the LLM profile that
// made the call has no price configured (older calls, renamed/deleted profiles).
type modelPrice struct {
	input  float64
	cached float64
	output float64
}

// referenceModelPrice matches the model string with the same precedence as the
// frontend price table: fast variants and specific families before their base.
func referenceModelPrice(model string) (modelPrice, bool) {
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return modelPrice{}, false
	}
	switch {
	case strings.Contains(m, "deepseek") && strings.Contains(m, "fast"):
		return modelPrice{input: 0.12, cached: 0.025, output: 0.45}, true
	case strings.Contains(m, "deepseek"):
		return modelPrice{input: 0.10, cached: 0.013, output: 0.38}, true
	case strings.Contains(m, "glm") && strings.Contains(m, "flash"):
		return modelPrice{input: 0.12, cached: 0.025, output: 0.50}, true
	case strings.Contains(m, "glm5.3") || strings.Contains(m, "glm5.4") || strings.Contains(m, "glm-5.3") || strings.Contains(m, "glm-5.4"):
		return modelPrice{input: 1.0, cached: 0.15, output: 2.0}, true
	case strings.Contains(m, "kimi"):
		return modelPrice{input: 1.4, cached: 0.14, output: 2.8}, true
	case strings.Contains(m, "qwen4") || strings.Contains(m, "qwen3"):
		return modelPrice{input: 0.05, cached: 0.0085, output: 0.16}, true
	default:
		return modelPrice{}, false
	}
}

type profileRate struct {
	input, output, cacheRead, cacheWrite float64
}

// priceUsage prices one usage aggregate. A configured profile rate wins; when
// the profile is missing or unpriced, the reference model table is used as a
// fallback. priced=false means neither source knew the model.
func priceUsage(rates map[string]profileRate, profile, model string, input, output, cacheRead, cacheWrite int) (cost float64, priced bool) {
	if r, ok := rates[profile]; ok && (r.input > 0 || r.output > 0 || r.cacheRead > 0 || r.cacheWrite > 0) {
		fresh := max(input-cacheRead-cacheWrite, 0)
		return float64(fresh)/1e6*r.input + float64(output)/1e6*r.output +
			float64(cacheRead)/1e6*r.cacheRead + float64(cacheWrite)/1e6*r.cacheWrite, true
	}
	if rp, ok := referenceModelPrice(model); ok {
		fresh := max(input-cacheRead-cacheWrite, 0)
		// Reference table has one cache rate: use it for both read and write.
		return float64(fresh)/1e6*rp.input + float64(output)/1e6*rp.output +
			float64(cacheRead+cacheWrite)/1e6*rp.cached, true
	}
	return 0, false
}

func (d *DB) loadProfileRates() (map[string]profileRate, error) {
	rows, err := d.Query(`SELECT name, COALESCE(price_input_per_m,0), COALESCE(price_output_per_m,0), COALESCE(price_cache_read_per_m,0), COALESCE(price_cache_write_per_m,0) FROM llm_profiles ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]profileRate{}
	for rows.Next() {
		var name string
		var r profileRate
		if err := rows.Scan(&name, &r.input, &r.output, &r.cacheRead, &r.cacheWrite); err != nil {
			return nil, err
		}
		if _, exists := out[name]; !exists {
			out[name] = r
		}
	}
	return out, rows.Err()
}

type usageCost struct {
	Cost     float64
	Priced   int
	Unpriced int
}

// taskUsageCosts groups llm_usage by task/profile/model and prices every group.
// where is an optional SQL fragment starting with " AND " applied to u.
func (d *DB) taskUsageCosts(where string, args ...any) (map[string]usageCost, error) {
	rates, err := d.loadProfileRates()
	if err != nil {
		return nil, err
	}
	rows, err := d.Query(`
SELECT COALESCE(u.task_id,''), COALESCE(u.profile_name,''), COALESCE(u.model,''),
       COUNT(*), COALESCE(SUM(u.input_tokens),0), COALESCE(SUM(u.output_tokens),0),
       COALESCE(SUM(u.cache_read),0), COALESCE(SUM(u.cache_write),0)
FROM llm_usage u
WHERE u.task_id IS NOT NULL AND u.task_id <> ''`+where+`
GROUP BY u.task_id, u.profile_name, u.model`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]usageCost{}
	for rows.Next() {
		var taskID, profile, model string
		var calls, input, output, cacheRead, cacheWrite int
		if err := rows.Scan(&taskID, &profile, &model, &calls, &input, &output, &cacheRead, &cacheWrite); err != nil {
			return nil, err
		}
		cur := out[taskID]
		if cost, ok := priceUsage(rates, profile, model, input, output, cacheRead, cacheWrite); ok {
			cur.Cost += cost
			cur.Priced += calls
		} else {
			cur.Unpriced += calls
		}
		out[taskID] = cur
	}
	return out, rows.Err()
}

// TotalCostEur prices every llm_usage row (tasks and conversations) with the
// profile rates and the reference model fallback. priced is false when no row
// could be priced at all.
func (d *DB) TotalCostEur() (cost float64, unpricedCalls int, ok bool, err error) {
	if d == nil {
		return 0, 0, false, nil
	}
	rates, err := d.loadProfileRates()
	if err != nil {
		return 0, 0, false, err
	}
	rows, err := d.Query(`
SELECT COALESCE(profile_name,''), COALESCE(model,''), COUNT(*),
       COALESCE(SUM(input_tokens),0), COALESCE(SUM(output_tokens),0),
       COALESCE(SUM(cache_read),0), COALESCE(SUM(cache_write),0)
FROM llm_usage
GROUP BY profile_name, model`)
	if err != nil {
		return 0, 0, false, err
	}
	defer rows.Close()
	pricedCalls := 0
	for rows.Next() {
		var profile, model string
		var calls, input, output, cacheRead, cacheWrite int
		if err := rows.Scan(&profile, &model, &calls, &input, &output, &cacheRead, &cacheWrite); err != nil {
			return 0, 0, false, err
		}
		if c, pr := priceUsage(rates, profile, model, input, output, cacheRead, cacheWrite); pr {
			cost += c
			pricedCalls += calls
		} else {
			unpricedCalls += calls
		}
	}
	if err := rows.Err(); err != nil {
		return 0, 0, false, err
	}
	return cost, unpricedCalls, pricedCalls > 0, nil
}
