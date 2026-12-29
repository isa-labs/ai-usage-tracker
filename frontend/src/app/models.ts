/** Tipos que espelham as respostas da API (veja api/internal/model/event.go). */

export type Tool = 'devin' | 'copilot' | 'bedrock';

export interface ToolSummary {
  quantity: number;
  cost_usd: number;
  events: number;
}

export interface Summary {
  developer_id: string;
  month: string;
  total_cost_usd: number;
  total_events: number;
  by_tool: Record<Tool, ToolSummary>;
  last_activity: string | null;
}

export interface EventItem {
  event_id: string;
  tool: Tool;
  quantity: number;
  cost_usd: number;
  timestamp: string;
}

export interface EventPage {
  items: EventItem[];
  next_token?: string;
}

/** Ferramentas na ordem de exibição, com a unidade de `quantity` de cada uma. */
export const TOOLS: ReadonlyArray<{ id: Tool; label: string; unit: string }> = [
  { id: 'devin', label: 'Devin', unit: 'ACUs' },
  { id: 'copilot', label: 'Copilot', unit: 'requisições' },
  { id: 'bedrock', label: 'Bedrock', unit: 'tokens' },
];
