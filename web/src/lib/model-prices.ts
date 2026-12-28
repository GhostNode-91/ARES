// Rates per 1M tokens for the models ARES can call, in US dollars.
//
// They come from the provider's public model list (api.refuseless.com, taken on
// 2026-12-28) and are only a reference: a provider may change them at any time,
// so the card that uses them calls its total an estimate. Update this table when
// the price changes; nothing else depends on it.
export type ModelPrice = {
  // Display name, in the provider's wording.
  label: string;
  input: number;
  cached: number;
  output: number;
};

// Order matters: the first rule whose pattern matches the model string wins, so
// the "-fast" and vendor-prefixed variants must come before their family.
const RULES: { test: RegExp; price: ModelPrice }[] = [
  {
    test: /deepseek.*(fast|-fast)/i,
    price: { label: "DeepSeek V4.1 Flash 1214 Fast", input: 0.12, cached: 0.025, output: 0.45 },
  },
  {
    // "deepseek-flash" is the short name the provider reports for the 1214
    // flash model, so it shares the family rate.
    test: /deepseek/i,
    price: { label: "DeepSeek V4.1 Flash 1214", input: 0.1, cached: 0.013, output: 0.38 },
  },
  {
    test: /glm-?5\.?3.*flash/i,
    price: { label: "GLM 5.3 Flash", input: 0.12, cached: 0.025, output: 0.5 },
  },
  {
    test: /glm-?5\.[34]/i,
    price: { label: "GLM 5.3 / 5.4", input: 1, cached: 0.15, output: 2 },
  },
  {
    test: /kimi-k?3/i,
    price: { label: "Kimi K3.1 Pro", input: 1.4, cached: 0.14, output: 2.8 },
  },
  {
    test: /qwen4.*35b/i,
    price: { label: "Qwen4 35B", input: 0.05, cached: 0.0075, output: 0.16 },
  },
];

// priceFor returns the rate of the first rule that matches the model name, or
// null when no rule does (the card then shows counts without a cost).
export function priceFor(model: string): ModelPrice | null {
  const name = (model || "").trim();
  if (name === "") return null;
  for (const rule of RULES) if (rule.test.test(name)) return rule.price;
  return null;
}

// modelCost returns the cost of the given token counts, in US dollars. The
// provider bills cached input at its own rate, and input_tokens already counts
// the cached part, so the two are separated before multiplying.
export function modelCost(
  price: ModelPrice,
  inputTokens: number,
  cachedTokens: number,
  outputTokens: number,
): number {
  const cached = Math.min(Math.max(cachedTokens, 0), Math.max(inputTokens, 0));
  const fresh = Math.max(inputTokens - cached, 0);
  return (fresh * price.input + cached * price.cached + Math.max(outputTokens, 0) * price.output) / 1_000_000;
}

// priceRows lists the distinct rates, for the note under the cost card.
export function priceRows(): ModelPrice[] {
  const seen = new Set<string>();
  const out: ModelPrice[] = [];
  for (const rule of RULES) {
    if (seen.has(rule.price.label)) continue;
    seen.add(rule.price.label);
    out.push(rule.price);
  }
  return out;
}
