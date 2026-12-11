import { useEffect, useMemo, useState } from 'react';
import {
  X,
  Copy,
  Check,
  Trash2,
  Terminal,
  ChevronRight,
  ChevronDown,
  Wrench,
  Brain,
  Image as ImageIcon,
  FileText,
} from 'lucide-react';
import type { RequestLogDetail } from '../types';
import { RequestCacheComparison } from './RequestCacheComparison';
import { useI18n } from '../i18n';
import {
  formatExactNumber,
  formatLatency,
  formatPercent,
  formatTimestamp,
  formatUSD,
  prettyJSON,
  protocolLabel,
} from '../utils/format';

interface Props {
  detail: RequestLogDetail | null;
  loading: boolean;
  onClose: () => void;
  onDelete: (id: number) => void;
}

type TabKey = 'conversation' | 'request' | 'response' | 'headers';

interface ParsedToolCall {
  id?: string;
  name: string;
  args: string;
}

interface ParsedToolResult {
  id?: string;
  name?: string;
  content: string;
  isError?: boolean;
}

interface StructuredMessage {
  role: string;
  textBlocks: string[];
  thinkingBlocks: string[];
  toolCalls: ParsedToolCall[];
  toolResults: ParsedToolResult[];
  imageCount: number;
}

interface ParsedRequestData {
  systemPrompts: string[];
  declaredTools: { name: string; description?: string }[];
  messages: StructuredMessage[];
}

interface ParsedResponseData {
  text: string;
  thinking: string;
  toolCalls: ParsedToolCall[];
}

interface SSEFrame {
  index: number;
  event: string;
  data: string;
  isDone: boolean;
}

function stringifyPart(v: unknown): string {
  if (typeof v === 'string') return v;
  if (v === null || v === undefined) return '';
  if (Array.isArray(v)) {
    return v
      .map((item) => {
        if (typeof item === 'string') return item;
        if (item && typeof item === 'object') {
          const obj = item as Record<string, unknown>;
          if (typeof obj.text === 'string') return obj.text;
          if (typeof obj.content === 'string') return obj.content;
        }
        return JSON.stringify(item, null, 2);
      })
      .filter(Boolean)
      .join('\n');
  }
  try {
    return JSON.stringify(v, null, 2);
  } catch {
    return String(v);
  }
}

function tryPretty(raw: string): string {
  if (!raw) return '';
  try {
    return JSON.stringify(JSON.parse(raw), null, 2);
  } catch {
    return raw;
  }
}

function parseRequestPayload(reqBody: string): ParsedRequestData {
  const empty: ParsedRequestData = { systemPrompts: [], declaredTools: [], messages: [] };
  if (!reqBody) return empty;
  try {
    const parsed = JSON.parse(reqBody) as Record<string, unknown>;
    const systemPrompts: string[] = [];
    const declaredTools: { name: string; description?: string }[] = [];
    const messages: StructuredMessage[] = [];

    // System prompts (Anthropic `system`, Responses `instructions`, Gemini `systemInstruction`)
    if (typeof parsed.system === 'string' && parsed.system.trim()) {
      systemPrompts.push(parsed.system);
    } else if (Array.isArray(parsed.system)) {
      const joined = parsed.system
        .map((p) => (p && typeof p === 'object' ? (p as { text?: string }).text ?? '' : String(p ?? '')))
        .filter(Boolean)
        .join('\n\n');
      if (joined) systemPrompts.push(joined);
    }
    if (typeof parsed.instructions === 'string' && parsed.instructions.trim()) {
      systemPrompts.push(parsed.instructions);
    }
    if (parsed.systemInstruction && typeof parsed.systemInstruction === 'object') {
      const parts = (parsed.systemInstruction as { parts?: { text?: string }[] }).parts;
      if (Array.isArray(parts)) {
        const joined = parts.map((p) => p?.text ?? '').filter(Boolean).join('\n');
        if (joined) systemPrompts.push(joined);
      }
    }

    // Declared tools (OpenAI Chat, Responses, Anthropic, Gemini)
    if (Array.isArray(parsed.tools)) {
      for (const t of parsed.tools) {
        if (!t || typeof t !== 'object') continue;
        const tool = t as Record<string, unknown>;
        if (tool.type === 'function' && tool.function && typeof tool.function === 'object') {
          const fn = tool.function as Record<string, unknown>;
          if (typeof fn.name === 'string') {
            declaredTools.push({
              name: fn.name,
              description: typeof fn.description === 'string' ? fn.description : undefined,
            });
          }
        } else if (typeof tool.name === 'string') {
          declaredTools.push({
            name: tool.name,
            description: typeof tool.description === 'string' ? tool.description : undefined,
          });
        } else if (Array.isArray(tool.functionDeclarations)) {
          for (const fd of tool.functionDeclarations) {
            if (fd && typeof fd === 'object' && typeof (fd as { name?: unknown }).name === 'string') {
              const f = fd as { name: string; description?: string };
              declaredTools.push({ name: f.name, description: f.description });
            }
          }
        }
      }
    }

    // OpenAI Chat / Anthropic messages[]
    if (Array.isArray(parsed.messages)) {
      for (const rawMsg of parsed.messages) {
        if (!rawMsg || typeof rawMsg !== 'object') continue;
        const m = rawMsg as Record<string, unknown>;
        const role = typeof m.role === 'string' ? m.role : 'user';

        if (role === 'system' || role === 'developer') {
          const text = stringifyPart(m.content);
          if (text.trim()) systemPrompts.push(text);
          continue;
        }

        const msg: StructuredMessage = {
          role,
          textBlocks: [],
          thinkingBlocks: [],
          toolCalls: [],
          toolResults: [],
          imageCount: 0,
        };

        // OpenAI tool role result
        if (role === 'tool') {
          msg.toolResults.push({
            id: typeof m.tool_call_id === 'string' ? m.tool_call_id : undefined,
            name: typeof m.name === 'string' ? m.name : undefined,
            content: stringifyPart(m.content),
          });
          messages.push(msg);
          continue;
        }

        // OpenAI assistant tool_calls
        if (Array.isArray(m.tool_calls)) {
          for (const tc of m.tool_calls) {
            if (!tc || typeof tc !== 'object') continue;
            const tcObj = tc as Record<string, unknown>;
            const fn = (tcObj.function && typeof tcObj.function === 'object'
              ? tcObj.function
              : {}) as Record<string, unknown>;
            msg.toolCalls.push({
              id: typeof tcObj.id === 'string' ? tcObj.id : undefined,
              name: typeof fn.name === 'string' ? fn.name : 'function',
              args: tryPretty(typeof fn.arguments === 'string' ? fn.arguments : stringifyPart(fn.arguments)),
            });
          }
        }

        if (typeof m.content === 'string') {
          if (m.content) msg.textBlocks.push(m.content);
        } else if (Array.isArray(m.content)) {
          for (const rawPart of m.content) {
            if (!rawPart || typeof rawPart !== 'object') {
              if (typeof rawPart === 'string' && rawPart) msg.textBlocks.push(rawPart);
              continue;
            }
            const part = rawPart as Record<string, unknown>;
            const pType = typeof part.type === 'string' ? part.type : '';
            if (pType === 'thinking' || pType === 'redacted_thinking') {
              const th = typeof part.thinking === 'string' ? part.thinking : stringifyPart(part);
              if (th) msg.thinkingBlocks.push(th);
            } else if (pType === 'tool_use') {
              msg.toolCalls.push({
                id: typeof part.id === 'string' ? part.id : undefined,
                name: typeof part.name === 'string' ? part.name : 'tool',
                args: stringifyPart(part.input ?? {}),
              });
            } else if (pType === 'tool_result') {
              msg.toolResults.push({
                id: typeof part.tool_use_id === 'string' ? part.tool_use_id : undefined,
                content: stringifyPart(part.content),
                isError: Boolean(part.is_error),
              });
            } else if (
              pType === 'image' ||
              pType === 'image_url' ||
              pType === 'input_image'
            ) {
              msg.imageCount += 1;
            } else if (typeof part.text === 'string' && part.text) {
              msg.textBlocks.push(part.text);
            } else if (typeof part.content === 'string' && part.content) {
              msg.textBlocks.push(part.content);
            }
          }
        }
        messages.push(msg);
      }
    }

    // OpenAI Responses input (string or array)
    if (typeof parsed.input === 'string' && parsed.input) {
      messages.push({
        role: 'user',
        textBlocks: [parsed.input],
        thinkingBlocks: [],
        toolCalls: [],
        toolResults: [],
        imageCount: 0,
      });
    } else if (Array.isArray(parsed.input)) {
      for (const rawItem of parsed.input) {
        if (!rawItem || typeof rawItem !== 'object') continue;
        const item = rawItem as Record<string, unknown>;
        if (item.type === 'function_call') {
          messages.push({
            role: 'assistant',
            textBlocks: [],
            thinkingBlocks: [],
            toolCalls: [
              {
                id: typeof item.call_id === 'string' ? item.call_id : undefined,
                name: typeof item.name === 'string' ? item.name : 'function',
                args: tryPretty(typeof item.arguments === 'string' ? item.arguments : stringifyPart(item.arguments)),
              },
            ],
            toolResults: [],
            imageCount: 0,
          });
          continue;
        }
        if (item.type === 'function_call_output') {
          messages.push({
            role: 'tool',
            textBlocks: [],
            thinkingBlocks: [],
            toolCalls: [],
            toolResults: [
              {
                id: typeof item.call_id === 'string' ? item.call_id : undefined,
                content: stringifyPart(item.output),
              },
            ],
            imageCount: 0,
          });
          continue;
        }
        const role = typeof item.role === 'string' ? item.role : 'user';
        const msg: StructuredMessage = {
          role,
          textBlocks: [],
          thinkingBlocks: [],
          toolCalls: [],
          toolResults: [],
          imageCount: 0,
        };
        if (typeof item.content === 'string') {
          msg.textBlocks.push(item.content);
        } else if (Array.isArray(item.content)) {
          for (const rawPart of item.content) {
            if (!rawPart || typeof rawPart !== 'object') continue;
            const part = rawPart as Record<string, unknown>;
            if (part.type === 'input_image' || part.type === 'image_url') {
              msg.imageCount += 1;
            } else if (typeof part.text === 'string' && part.text) {
              msg.textBlocks.push(part.text);
            }
          }
        }
        if (role === 'system' || role === 'developer') {
          const joined = msg.textBlocks.join('\n');
          if (joined) systemPrompts.push(joined);
        } else if (msg.textBlocks.length > 0 || msg.imageCount > 0) {
          messages.push(msg);
        }
      }
    }

    // Gemini contents[]
    if (Array.isArray(parsed.contents)) {
      for (const rawC of parsed.contents) {
        if (!rawC || typeof rawC !== 'object') continue;
        const c = rawC as Record<string, unknown>;
        const msg: StructuredMessage = {
          role: typeof c.role === 'string' ? c.role : 'user',
          textBlocks: [],
          thinkingBlocks: [],
          toolCalls: [],
          toolResults: [],
          imageCount: 0,
        };
        if (Array.isArray(c.parts)) {
          for (const rawP of c.parts) {
            if (!rawP || typeof rawP !== 'object') continue;
            const p = rawP as Record<string, unknown>;
            if (typeof p.text === 'string' && p.text) {
              msg.textBlocks.push(p.text);
            } else if (p.inlineData || p.fileData) {
              msg.imageCount += 1;
            } else if (p.functionCall && typeof p.functionCall === 'object') {
              const fc = p.functionCall as { name?: string; args?: unknown };
              msg.toolCalls.push({
                name: fc.name || 'functionCall',
                args: stringifyPart(fc.args ?? {}),
              });
            } else if (p.functionResponse && typeof p.functionResponse === 'object') {
              const fr = p.functionResponse as { name?: string; response?: unknown };
              msg.toolResults.push({
                name: fr.name,
                content: stringifyPart(fr.response),
              });
            }
          }
        }
        messages.push(msg);
      }
    }

    return { systemPrompts, declaredTools, messages };
  } catch {
    return empty;
  }
}

function parseSSEFrames(raw: string): SSEFrame[] {
  if (!raw) return [];
  const frames: SSEFrame[] = [];
  const lines = raw.split(/\r?\n/);
  let currentEvent = 'message';
  let dataLines: string[] = [];

  const flush = () => {
    if (dataLines.length === 0) return;
    const payload = dataLines.join('\n').trim();
    frames.push({
      index: frames.length + 1,
      event: currentEvent,
      data: payload,
      isDone: payload === '[DONE]',
    });
    currentEvent = 'message';
    dataLines = [];
  };

  for (const line of lines) {
    if (line.trim() === '') {
      flush();
      continue;
    }
    if (line.startsWith('event:')) {
      currentEvent = line.slice(6).trim() || 'message';
    } else if (line.startsWith('data:')) {
      dataLines.push(line.slice(5).trimStart());
    } else {
      const trimmed = line.trim();
      if (trimmed.startsWith('{')) {
        flush();
        frames.push({
          index: frames.length + 1,
          event: 'chunk',
          data: trimmed,
          isDone: false,
        });
      }
    }
  }
  flush();
  return frames;
}

function parseResponsePayload(
  respBody: string,
  isStream: boolean,
  fallbackText: string,
): ParsedResponseData {
  if (!respBody) {
    return { text: fallbackText, thinking: '', toolCalls: [] };
  }

  const trimmedResp = respBody.trimStart();
  const looksLikeNDJSON = trimmedResp.startsWith('{') && respBody.includes('\n{');
  if (isStream || trimmedResp.startsWith('data:') || trimmedResp.startsWith('event:') || looksLikeNDJSON) {
    const frames = parseSSEFrames(respBody);
    const textChunks: string[] = [];
    const thinkingChunks: string[] = [];
    const oaiTools = new Map<number, { id?: string; name: string; args: string }>();
    const claudeBlocks = new Map<number, { id?: string; name: string; args: string }>();

    for (const f of frames) {
      if (f.isDone || !f.data.startsWith('{')) continue;
      try {
        const obj = JSON.parse(f.data) as Record<string, unknown>;

        // OpenAI Chat stream delta
        if (Array.isArray(obj.choices)) {
          for (const ch of obj.choices) {
            if (!ch || typeof ch !== 'object') continue;
            const delta = ((ch as Record<string, unknown>).delta ?? {}) as Record<string, unknown>;
            if (typeof delta.content === 'string') textChunks.push(delta.content);
            if (typeof delta.reasoning_content === 'string') thinkingChunks.push(delta.reasoning_content);
            if (typeof delta.reasoning === 'string') thinkingChunks.push(delta.reasoning);
            if (typeof delta.thinking === 'string') thinkingChunks.push(delta.thinking);
            if (Array.isArray(delta.tool_calls)) {
              for (const tc of delta.tool_calls) {
                if (!tc || typeof tc !== 'object') continue;
                const t = tc as Record<string, unknown>;
                const idx = typeof t.index === 'number' ? t.index : 0;
                const cur = oaiTools.get(idx) ?? { name: '', args: '' };
                if (typeof t.id === 'string') cur.id = t.id;
                const fn = (t.function && typeof t.function === 'object' ? t.function : {}) as Record<string, unknown>;
                if (typeof fn.name === 'string') cur.name += fn.name;
                if (typeof fn.arguments === 'string') cur.args += fn.arguments;
                oaiTools.set(idx, cur);
              }
            }
          }
        }

        // OpenAI Responses stream delta
        if (obj.type === 'response.output_text.delta' && typeof obj.delta === 'string') {
          textChunks.push(obj.delta);
        }
        if (obj.type === 'response.reasoning_summary_text.delta' && typeof obj.delta === 'string') {
          thinkingChunks.push(obj.delta);
        }

        // Anthropic stream events
        if (obj.type === 'content_block_start' && obj.content_block && typeof obj.content_block === 'object') {
          const idx = typeof obj.index === 'number' ? obj.index : 0;
          const cb = obj.content_block as Record<string, unknown>;
          if (cb.type === 'tool_use') {
            claudeBlocks.set(idx, {
              id: typeof cb.id === 'string' ? cb.id : undefined,
              name: typeof cb.name === 'string' ? cb.name : 'tool',
              args: '',
            });
          }
        }
        if (obj.type === 'content_block_delta' && obj.delta && typeof obj.delta === 'object') {
          const idx = typeof obj.index === 'number' ? obj.index : 0;
          const d = obj.delta as Record<string, unknown>;
          if (d.type === 'text_delta' && typeof d.text === 'string') textChunks.push(d.text);
          if (d.type === 'thinking_delta' && typeof d.thinking === 'string') thinkingChunks.push(d.thinking);
          if (d.type === 'input_json_delta' && typeof d.partial_json === 'string') {
            const cur = claudeBlocks.get(idx);
            if (cur) cur.args += d.partial_json;
          }
        }

        // Gemini SSE candidates
        if (Array.isArray(obj.candidates)) {
          for (const cand of obj.candidates) {
            const content = (cand as { content?: { parts?: Record<string, unknown>[] } })?.content;
            if (Array.isArray(content?.parts)) {
              for (const p of content.parts) {
                if (typeof p.text === 'string') textChunks.push(p.text);
              }
            }
          }
        }
      } catch {
        // ignore partial JSON chunks
      }
    }

    const toolCalls: ParsedToolCall[] = [
      ...Array.from(oaiTools.values()).map((t) => ({ ...t, args: tryPretty(t.args) })),
      ...Array.from(claudeBlocks.values()).map((t) => ({ ...t, args: tryPretty(t.args) })),
    ];

    return {
      text: textChunks.join('') || fallbackText,
      thinking: thinkingChunks.join(''),
      toolCalls,
    };
  }

  // Non-streaming JSON
  try {
    const obj = JSON.parse(respBody) as Record<string, unknown>;
    const texts: string[] = [];
    const thinkings: string[] = [];
    const toolCalls: ParsedToolCall[] = [];

    if (Array.isArray(obj.choices)) {
      for (const ch of obj.choices) {
        if (!ch || typeof ch !== 'object') continue;
        const m = ((ch as Record<string, unknown>).message ?? {}) as Record<string, unknown>;
        if (typeof m.content === 'string') texts.push(m.content);
        if (typeof m.reasoning_content === 'string') thinkings.push(m.reasoning_content);
        if (typeof m.reasoning === 'string') thinkings.push(m.reasoning);
        if (Array.isArray(m.tool_calls)) {
          for (const tc of m.tool_calls) {
            if (!tc || typeof tc !== 'object') continue;
            const t = tc as Record<string, unknown>;
            const fn = (t.function && typeof t.function === 'object' ? t.function : {}) as Record<string, unknown>;
            toolCalls.push({
              id: typeof t.id === 'string' ? t.id : undefined,
              name: typeof fn.name === 'string' ? fn.name : 'function',
              args: tryPretty(typeof fn.arguments === 'string' ? fn.arguments : stringifyPart(fn.arguments)),
            });
          }
        }
      }
    }

    if (Array.isArray(obj.content)) {
      for (const block of obj.content) {
        if (!block || typeof block !== 'object') continue;
        const b = block as Record<string, unknown>;
        if (b.type === 'text' && typeof b.text === 'string') texts.push(b.text);
        if (b.type === 'thinking' && typeof b.thinking === 'string') thinkings.push(b.thinking);
        if (b.type === 'tool_use') {
          toolCalls.push({
            id: typeof b.id === 'string' ? b.id : undefined,
            name: typeof b.name === 'string' ? b.name : 'tool',
            args: stringifyPart(b.input ?? {}),
          });
        }
      }
    }

    if (Array.isArray(obj.output)) {
      for (const item of obj.output) {
        if (!item || typeof item !== 'object') continue;
        const it = item as Record<string, unknown>;
        if (it.type === 'function_call') {
          toolCalls.push({
            id: typeof it.call_id === 'string' ? it.call_id : undefined,
            name: typeof it.name === 'string' ? it.name : 'function',
            args: tryPretty(typeof it.arguments === 'string' ? it.arguments : stringifyPart(it.arguments)),
          });
        } else if (Array.isArray(it.content)) {
          for (const part of it.content) {
            if (part && typeof part === 'object' && typeof (part as { text?: string }).text === 'string') {
              texts.push((part as { text: string }).text);
            }
          }
        }
      }
    }

    if (Array.isArray(obj.candidates)) {
      for (const cand of obj.candidates) {
        const content = (cand as { content?: { parts?: Record<string, unknown>[] } })?.content;
        if (Array.isArray(content?.parts)) {
          for (const p of content.parts) {
            if (typeof p.text === 'string') texts.push(p.text);
            if (p.functionCall && typeof p.functionCall === 'object') {
              const fc = p.functionCall as { name?: string; args?: unknown };
              toolCalls.push({
                name: fc.name || 'functionCall',
                args: stringifyPart(fc.args ?? {}),
              });
            }
          }
        }
      }
    }

    return {
      text: texts.join('\n') || fallbackText,
      thinking: thinkings.join('\n'),
      toolCalls,
    };
  } catch {
    return { text: fallbackText, thinking: '', toolCalls: [] };
  }
}

function parseHeadersMap(raw: string): [string, string][] {
  if (!raw) return [];
  try {
    const obj = JSON.parse(raw) as Record<string, string>;
    return Object.entries(obj).sort(([a], [b]) => a.localeCompare(b));
  } catch {
    return [];
  }
}

function buildCurlCommand(detail: RequestLogDetail, reqHeaders: [string, string][]): string {
  const method = detail.method || 'POST';
  const origin = typeof window !== 'undefined' ? window.location.origin : 'http://127.0.0.1:8317';
  const url = `${origin}${detail.path || '/v1/chat/completions'}`;
  const parts: string[] = [`curl -X ${method} '${url}'`];

  let hasAuth = false;
  let hasContentType = false;
  for (const [k, v] of reqHeaders) {
    const lower = k.toLowerCase();
    if (lower === 'authorization' || lower === 'x-api-key' || lower === 'x-goog-api-key') {
      hasAuth = true;
      continue;
    }
    if (lower === 'host' || lower === 'content-length' || lower === 'cookie' || lower === 'accept-encoding') {
      continue;
    }
    if (lower === 'content-type') hasContentType = true;
    parts.push(`  -H '${k}: ${v.replace(/'/g, "'\\''")}'`);
  }
  if (!hasContentType && detail.request_body) {
    parts.push(`  -H 'Content-Type: application/json'`);
  }
  if (hasAuth || detail.api_key_masked) {
    parts.push(`  -H 'Authorization: Bearer $CPA_API_KEY'`);
  }
  if (detail.request_body) {
    parts.push(`  -d '${detail.request_body.replace(/'/g, "'\\''")}'`);
  }
  return parts.join(' \\\n');
}

function HighlightedJSON({ text }: { text: string }) {
  const formatted = prettyJSON(text);
  if (!formatted) {
    return <span className="text-[#8C96A5]">(empty)</span>;
  }

  const lines = formatted.split('\n');
  const MAX_HIGHLIGHT_LINES = 1500;
  if (lines.length > MAX_HIGHLIGHT_LINES) {
    return <>{formatted}</>;
  }

  const tokenRe =
    /("(?:\\.|[^"\\])*")\s*:|("(?:\\.|[^"\\])*")|(-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)|\b(true|false|null)\b/g;

  return (
    <>
      {lines.map((line, lineIdx) => {
        const nodes: React.ReactNode[] = [];
        let last = 0;
        tokenRe.lastIndex = 0;
        let match: RegExpExecArray | null;
        let keyIdx = 0;
        while ((match = tokenRe.exec(line)) !== null) {
          if (match.index > last) {
            nodes.push(line.slice(last, match.index));
          }
          if (match[1] !== undefined) {
            nodes.push(
              <span key={keyIdx++} className="text-[#0369A1] font-medium">
                {match[1]}
              </span>,
            );
            nodes.push(':');
          } else if (match[2] !== undefined) {
            nodes.push(
              <span key={keyIdx++} className="text-[#047857]">
                {match[2]}
              </span>,
            );
          } else if (match[3] !== undefined) {
            nodes.push(
              <span key={keyIdx++} className="text-[#B45309]">
                {match[3]}
              </span>,
            );
          } else if (match[4] !== undefined) {
            nodes.push(
              <span key={keyIdx++} className="text-[#7C3AED] font-medium">
                {match[4]}
              </span>,
            );
          }
          last = tokenRe.lastIndex;
        }
        if (last < line.length) {
          nodes.push(line.slice(last));
        }
        return (
          <div key={lineIdx} className="leading-5">
            {nodes.length > 0 ? nodes : ' '}
          </div>
        );
      })}
    </>
  );
}

function RichCodeText({
  text,
  copiedKey,
  onCopy,
  copyPrefix,
}: {
  text: string;
  copiedKey: string | null;
  onCopy: (key: string, val: string) => void;
  copyPrefix: string;
}) {
  const { t } = useI18n();
  const segments: { kind: 'text' | 'code'; lang?: string; content: string }[] = [];
  const fenceRe = /```([a-zA-Z0-9_+-]*)\n([\s\S]*?)```/g;
  let last = 0;
  let m: RegExpExecArray | null;
  while ((m = fenceRe.exec(text)) !== null) {
    if (m.index > last) {
      const pre = text.slice(last, m.index);
      if (pre.trim()) segments.push({ kind: 'text', content: pre });
    }
    segments.push({ kind: 'code', lang: m[1] || 'text', content: m[2] });
    last = fenceRe.lastIndex;
  }
  if (last < text.length) {
    const tail = text.slice(last);
    if (tail.trim()) segments.push({ kind: 'text', content: tail });
  }
  if (segments.length === 0) {
    segments.push({ kind: 'text', content: text });
  }

  return (
    <div className="space-y-2.5">
      {segments.map((seg, idx) =>
        seg.kind === 'code' ? (
          <div
            key={idx}
            className="rounded-md overflow-hidden border border-[#1E293B] bg-[#0F172A] text-[#E2E8F0]"
          >
            <div className="px-3 py-1.5 bg-[#1E293B] flex items-center justify-between text-[11px] font-mono">
              <span className="text-[#94A3B8]">{seg.lang}</span>
              <button
                type="button"
                onClick={() => onCopy(`${copyPrefix}-code-${idx}`, seg.content)}
                className="inline-flex items-center gap-1 text-[#CBD5E1] hover:text-white"
              >
                {copiedKey === `${copyPrefix}-code-${idx}` ? (
                  <Check className="w-3 h-3 text-[#34D399]" />
                ) : (
                  <Copy className="w-3 h-3" />
                )}
                {copiedKey === `${copyPrefix}-code-${idx}` ? t('detail.copied') : t('detail.copyCode')}
              </button>
            </div>
            <pre className="p-3 text-xs font-mono overflow-x-auto leading-relaxed">
              {seg.content}
            </pre>
          </div>
        ) : (
          <pre
            key={idx}
            className="text-xs whitespace-pre-wrap break-words font-mono text-[#121826] leading-relaxed"
          >
            {seg.content.trim()}
          </pre>
        ),
      )}
    </div>
  );
}

function CollapsibleText({
  content,
  maxLines = 8,
}: {
  content: string;
  maxLines?: number;
}) {
  const { t } = useI18n();
  const [expanded, setExpanded] = useState(false);
  const lines = content.split('\n');
  const isLong = lines.length > maxLines || content.length > 900;
  const shown = expanded || !isLong ? content : lines.slice(0, maxLines).join('\n').slice(0, 700) + '...';

  return (
    <div className="space-y-1.5">
      <pre className="text-xs whitespace-pre-wrap break-words font-mono text-[#121826] leading-relaxed">
        {shown}
      </pre>
      {isLong && (
        <button
          type="button"
          onClick={() => setExpanded((v) => !v)}
          className="text-[11px] font-medium text-[#1D4ED8] hover:underline"
        >
          {expanded ? t('detail.showLess') : t('detail.showMore', { lines: lines.length })}
        </button>
      )}
    </div>
  );
}

export function LogDetailDrawer({ detail, loading, onClose, onDelete }: Props) {
  const { t } = useI18n();
  const [tab, setTab] = useState<TabKey>('conversation');
  const [copied, setCopied] = useState<string | null>(null);
  const [showSystem, setShowSystem] = useState(false);
  const [showTools, setShowTools] = useState(false);
  const [showThinking, setShowThinking] = useState(false);
  const [reqFormat, setReqFormat] = useState<'formatted' | 'raw'>('formatted');
  const [respMode, setRespMode] = useState<'parsed' | 'raw'>('parsed');

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose]);

  const copyText = (key: string, text: string) => {
    navigator.clipboard.writeText(text);
    setCopied(key);
    setTimeout(() => setCopied(null), 1500);
  };

  const parsedReq = useMemo(
    () => (detail ? parseRequestPayload(detail.request_body) : { systemPrompts: [], declaredTools: [], messages: [] }),
    [detail],
  );
  const parsedResp = useMemo(
    () =>
      detail
        ? parseResponsePayload(detail.response_body, detail.is_stream, detail.response_text)
        : { text: '', thinking: '', toolCalls: [] },
    [detail],
  );
  const sseFrames = useMemo(
    () => (detail && detail.is_stream ? parseSSEFrames(detail.response_body) : []),
    [detail],
  );
  const reqHeaders = useMemo(() => (detail ? parseHeadersMap(detail.request_headers) : []), [detail]);
  const respHeaders = useMemo(() => (detail ? parseHeadersMap(detail.response_headers) : []), [detail]);

  if (!detail && !loading) return null;

  const tps =
    detail && detail.output_tokens > 0 && detail.latency_ms > 0
      ? detail.output_tokens / (detail.latency_ms / 1000)
      : 0;
  const cacheDenom = detail ? detail.input_tokens + detail.cache_read_tokens + detail.cache_write_tokens : 0;
  const cacheHitRatio = detail && cacheDenom > 0 ? detail.cache_read_tokens / cacheDenom : 0;
  const totalMixTokens = detail
    ? detail.input_tokens +
      detail.cache_read_tokens +
      detail.cache_write_tokens +
      detail.output_tokens +
      detail.reasoning_tokens
    : 0;

  return (
    <div className="fixed inset-0 z-50 flex justify-end bg-black/25 backdrop-blur-[1px]" onClick={onClose}>
      <div
        className="w-full max-w-4xl bg-white h-full shadow-2xl border-l border-[#E2E6EC] flex flex-col"
        onClick={(e) => e.stopPropagation()}
      >
        {/* Header */}
        <div className="px-5 py-4 border-b border-[#E2E6EC] flex items-start justify-between gap-4">
          {loading || !detail ? (
            <div className="text-sm text-[#5A6577]">{t('detail.loading')}</div>
          ) : (
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-2">
                <span
                  className={`px-2 py-0.5 text-xs font-mono font-semibold rounded ${
                    detail.status_code >= 200 && detail.status_code < 300
                      ? 'bg-[#ECFDF5] text-[#047857]'
                      : 'bg-[#FFF1F2] text-[#BE123C]'
                  }`}
                >
                  {detail.status_code || 'ERR'}
                </span>
                <span className="font-mono text-xs font-semibold text-[#121826]">
                  {detail.method} {detail.path}
                </span>
                <span className="px-1.5 py-0.5 text-[11px] rounded bg-[#F6F7F9] border border-[#E2E6EC] text-[#5A6577]">
                  {protocolLabel(detail.protocol)}
                </span>
                {detail.is_stream && (
                  <span className="px-1.5 py-0.5 text-[11px] rounded bg-[#EFF6FF] text-[#1D4ED8] font-mono">
                    SSE
                  </span>
                )}
              </div>
              <div className="mt-1.5 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-[#5A6577] font-mono tabular-nums">
                <span className="text-[#121826] font-medium">{detail.model || '(unknown)'}</span>
                <span>{formatTimestamp(detail.created_at)}</span>
                <span>{t('detail.latency')}: {formatLatency(detail.latency_ms)}</span>
                {detail.ttft_ms > 0 && <span>{t('detail.ttft')}: {formatLatency(detail.ttft_ms)}</span>}
                {tps > 0 && (
                  <span className="text-[#1D4ED8] font-medium">
                    {tps.toFixed(1)} tok/s
                  </span>
                )}
                {detail.provider && <span>{detail.provider}</span>}
              </div>
            </div>
          )}

          <div className="flex items-center gap-1.5 shrink-0">
            {detail && (
              <button
                type="button"
                onClick={() => copyText('curl', buildCurlCommand(detail, reqHeaders))}
                className="inline-flex items-center gap-1.5 px-2.5 py-1.5 text-xs font-medium rounded border border-[#E2E6EC] bg-white text-[#121826] hover:bg-[#F6F7F9]"
              >
                {copied === 'curl' ? (
                  <Check className="w-3.5 h-3.5 text-[#047857]" />
                ) : (
                  <Terminal className="w-3.5 h-3.5 text-[#5A6577]" />
                )}
                {copied === 'curl' ? t('detail.copied') : t('detail.copyCurl')}
              </button>
            )}
            {detail && (
              <button
                type="button"
                onClick={() => onDelete(detail.id)}
                title={t('detail.deleteTitle')}
                className="p-1.5 rounded hover:bg-[#FFF1F2] text-[#5A6577] hover:text-[#BE123C]"
              >
                <Trash2 className="w-4 h-4" />
              </button>
            )}
            <button
              type="button"
              onClick={onClose}
              className="p-1.5 rounded hover:bg-[#F6F7F9] text-[#5A6577] hover:text-[#121826]"
            >
              <X className="w-4 h-4" />
            </button>
          </div>
        </div>

        {/* Token & Cost Strip + Proportional Mix Bar */}
        {detail && (
          <div className="px-5 py-2.5 bg-[#F6F7F9] border-b border-[#E2E6EC] space-y-2">
            <div className="flex flex-wrap items-center gap-x-5 gap-y-1.5 text-xs font-mono tabular-nums">
              <div>
                <span className="text-[#5A6577]">{t('detail.input')}: </span>
                <span className="font-semibold text-[#121826]">{formatExactNumber(detail.input_tokens)}</span>
              </div>
              <div className="flex items-center gap-1.5">
                <span className="text-[#5A6577]">{t('detail.cacheRead')}: </span>
                <span className="font-semibold text-[#047857]">{formatExactNumber(detail.cache_read_tokens)}</span>
                {cacheDenom > 0 && detail.cache_read_tokens > 0 && (
                  <span className="px-1.5 py-0.5 text-[10px] rounded bg-[#ECFDF5] text-[#047857]">
                    {t('detail.cacheHit', { pct: formatPercent(cacheHitRatio) })}
                  </span>
                )}
              </div>
              <div>
                <span className="text-[#5A6577]">{t('detail.cacheWrite')}: </span>
                <span className="font-semibold text-[#B45309]">{formatExactNumber(detail.cache_write_tokens)}</span>
              </div>
              <div>
                <span className="text-[#5A6577]">{t('detail.output')}: </span>
                <span className="font-semibold text-[#121826]">{formatExactNumber(detail.output_tokens)}</span>
              </div>
              {detail.reasoning_tokens > 0 && (
                <div>
                  <span className="text-[#5A6577]">{t('detail.reasoning')}: </span>
                  <span className="font-semibold text-[#7C3AED]">{formatExactNumber(detail.reasoning_tokens)}</span>
                </div>
              )}
              <div>
                <span className="text-[#5A6577]">{t('detail.cost')}: </span>
                <span className="font-semibold text-[#1D4ED8]">{formatUSD(detail.cost_usd)}</span>
              </div>
              {detail.cache_savings_usd > 0 && (
                <div>
                  <span className="text-[#047857] font-medium">
                    {t('detail.saved')}: {formatUSD(detail.cache_savings_usd)}
                  </span>
                </div>
              )}
            </div>

            {totalMixTokens > 0 && (
              <div className="h-1.5 w-full rounded-full overflow-hidden bg-[#E2E6EC] flex">
                {detail.cache_read_tokens > 0 && (
                  <div
                    className="h-full bg-[#047857]"
                    style={{ width: `${(detail.cache_read_tokens / totalMixTokens) * 100}%` }}
                  />
                )}
                {detail.input_tokens > 0 && (
                  <div
                    className="h-full bg-[#1D4ED8]"
                    style={{ width: `${(detail.input_tokens / totalMixTokens) * 100}%` }}
                  />
                )}
                {detail.cache_write_tokens > 0 && (
                  <div
                    className="h-full bg-[#D97706]"
                    style={{ width: `${(detail.cache_write_tokens / totalMixTokens) * 100}%` }}
                  />
                )}
                {detail.output_tokens > 0 && (
                  <div
                    className="h-full bg-[#64748B]"
                    style={{ width: `${(detail.output_tokens / totalMixTokens) * 100}%` }}
                  />
                )}
                {detail.reasoning_tokens > 0 && (
                  <div
                    className="h-full bg-[#7C3AED]"
                    style={{ width: `${(detail.reasoning_tokens / totalMixTokens) * 100}%` }}
                  />
                )}
              </div>
            )}
            <RequestCacheComparison key={detail.id} id={detail.id} />
          </div>
        )}

        {/* Tabs */}
        <div className="px-5 border-b border-[#E2E6EC] flex items-center gap-4">
          {(
            [
              ['conversation', t('detail.tabConversation')],
              ['request', t('detail.tabRequest')],
              ['response', t('detail.tabResponse')],
              ['headers', t('detail.tabHeaders')],
            ] as [TabKey, string][]
          ).map(([k, label]) => (
            <button
              key={k}
              type="button"
              onClick={() => setTab(k)}
              className={`py-2.5 text-xs font-medium border-b-2 transition-colors ${
                tab === k
                  ? 'border-[#1D4ED8] text-[#1D4ED8]'
                  : 'border-transparent text-[#5A6577] hover:text-[#121826]'
              }`}
            >
              {label}
            </button>
          ))}
        </div>

        {/* Body */}
        {detail && (
          <div className="flex-1 overflow-y-auto p-5 space-y-4">
            {tab === 'conversation' && (
              <div className="space-y-4">
                {detail.error_message && (
                  <div className="p-3 rounded-md bg-[#FFF1F2] border border-[#FECDD3] text-xs text-[#BE123C] font-mono">
                    {t('detail.errorLabel')}: {detail.error_message}
                  </div>
                )}

                {/* Collapsible System Prompts */}
                {parsedReq.systemPrompts.length > 0 && (
                  <div className="border border-[#E2E6EC] rounded-md overflow-hidden">
                    <button
                      type="button"
                      onClick={() => setShowSystem((v) => !v)}
                      className="w-full px-3 py-2 bg-[#F6F7F9] flex items-center justify-between text-xs font-medium text-[#121826] hover:bg-[#EEF1F5]"
                    >
                      <span className="inline-flex items-center gap-2">
                        {showSystem ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronRight className="w-3.5 h-3.5" />}
                        <FileText className="w-3.5 h-3.5 text-[#5A6577]" />
                        {t('detail.systemPrompt')}
                        <span className="font-mono text-[11px] text-[#5A6577]">
                          ({formatExactNumber(parsedReq.systemPrompts.join('\n').length)} chars)
                        </span>
                      </span>
                      <span
                        onClick={(e) => {
                          e.stopPropagation();
                          copyText('sys', parsedReq.systemPrompts.join('\n\n'));
                        }}
                        className="inline-flex items-center gap-1 text-[11px] text-[#5A6577] hover:text-[#121826]"
                      >
                        {copied === 'sys' ? <Check className="w-3 h-3 text-[#047857]" /> : <Copy className="w-3 h-3" />}
                        {copied === 'sys' ? t('detail.copied') : t('detail.copy')}
                      </span>
                    </button>
                    {showSystem && (
                      <pre className="p-3 text-xs whitespace-pre-wrap break-words font-mono text-[#121826] bg-white max-h-80 overflow-y-auto border-t border-[#E2E6EC]">
                        {parsedReq.systemPrompts.join('\n\n---\n\n')}
                      </pre>
                    )}
                  </div>
                )}

                {/* Collapsible Declared Tools */}
                {parsedReq.declaredTools.length > 0 && (
                  <div className="border border-[#E2E6EC] rounded-md overflow-hidden">
                    <button
                      type="button"
                      onClick={() => setShowTools((v) => !v)}
                      className="w-full px-3 py-2 bg-[#F6F7F9] flex items-center justify-between text-xs font-medium text-[#121826] hover:bg-[#EEF1F5]"
                    >
                      <span className="inline-flex items-center gap-2">
                        {showTools ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronRight className="w-3.5 h-3.5" />}
                        <Wrench className="w-3.5 h-3.5 text-[#1D4ED8]" />
                        {t('detail.availableTools', { count: parsedReq.declaredTools.length })}
                      </span>
                    </button>
                    {showTools && (
                      <div className="p-3 bg-white border-t border-[#E2E6EC] flex flex-wrap gap-1.5">
                        {parsedReq.declaredTools.map((tool, i) => (
                          <span
                            key={i}
                            title={tool.description}
                            className="px-2 py-0.5 text-[11px] font-mono rounded bg-[#EFF6FF] text-[#1D4ED8] border border-[#BFDBFE]"
                          >
                            {tool.name}
                          </span>
                        ))}
                      </div>
                    )}
                  </div>
                )}

                {/* Messages */}
                {parsedReq.messages.length > 0 && (
                  <div className="space-y-2.5">
                    <h3 className="text-xs font-semibold text-[#5A6577]">
                      {t('detail.messages', { count: parsedReq.messages.length })}
                    </h3>
                    {parsedReq.messages.map((m, i) => (
                      <div key={i} className="border border-[#E2E6EC] rounded-md overflow-hidden">
                        <div className="px-3 py-1.5 bg-[#F6F7F9] border-b border-[#E2E6EC] flex items-center justify-between">
                          <span
                            className={`text-[11px] font-mono font-semibold ${
                              m.role === 'assistant'
                                ? 'text-[#1D4ED8]'
                                : m.role === 'tool'
                                  ? 'text-[#047857]'
                                  : 'text-[#121826]'
                            }`}
                          >
                            {m.role}
                          </span>
                          {m.imageCount > 0 && (
                            <span className="inline-flex items-center gap-1 px-1.5 py-0.5 text-[10px] rounded bg-[#EFF6FF] text-[#1D4ED8]">
                              <ImageIcon className="w-3 h-3" />
                              {t('detail.imageAttached', { count: m.imageCount })}
                            </span>
                          )}
                        </div>

                        <div className="p-3 space-y-2.5 bg-white">
                          {m.thinkingBlocks.map((th, ti) => (
                            <div
                              key={ti}
                              className="p-2.5 rounded border border-[#DDD6FE] bg-[#F5F3FF] text-xs font-mono text-[#4C1D95] whitespace-pre-wrap break-words"
                            >
                              <div className="font-semibold text-[11px] mb-1 inline-flex items-center gap-1">
                                <Brain className="w-3 h-3" /> {t('detail.thinking')}
                              </div>
                              <div>{th}</div>
                            </div>
                          ))}

                          {m.textBlocks.map((txt, ti) => (
                            <RichCodeText
                              key={ti}
                              text={txt}
                              copiedKey={copied}
                              onCopy={copyText}
                              copyPrefix={`msg-${i}-${ti}`}
                            />
                          ))}

                          {m.toolCalls.map((tc, ti) => (
                            <div key={ti} className="border border-[#BFDBFE] rounded bg-[#EFF6FF]/40 overflow-hidden">
                              <div className="px-2.5 py-1 bg-[#EFF6FF] border-b border-[#BFDBFE] flex items-center justify-between text-[11px] font-mono">
                                <span className="font-semibold text-[#1D4ED8] inline-flex items-center gap-1.5">
                                  <Wrench className="w-3 h-3" /> {tc.name}
                                  {tc.id && <span className="text-[#5A6577] font-normal">({tc.id})</span>}
                                </span>
                                <button
                                  type="button"
                                  onClick={() => copyText(`req-tc-${i}-${ti}`, tc.args)}
                                  className="text-[#5A6577] hover:text-[#121826]"
                                >
                                  {copied === `req-tc-${i}-${ti}` ? <Check className="w-3 h-3 text-[#047857]" /> : <Copy className="w-3 h-3" />}
                                </button>
                              </div>
                              <pre className="p-2.5 text-xs font-mono whitespace-pre-wrap break-words text-[#121826] max-h-60 overflow-y-auto">
                                {tc.args}
                              </pre>
                            </div>
                          ))}

                          {m.toolResults.map((tr, ti) => (
                            <div
                              key={ti}
                              className={`border rounded overflow-hidden ${
                                tr.isError
                                  ? 'border-[#FECDD3] bg-[#FFF1F2]/40'
                                  : 'border-[#A7F3D0] bg-[#ECFDF5]/40'
                              }`}
                            >
                              <div
                                className={`px-2.5 py-1 border-b text-[11px] font-mono font-semibold ${
                                  tr.isError
                                    ? 'bg-[#FFF1F2] border-[#FECDD3] text-[#BE123C]'
                                    : 'bg-[#ECFDF5] border-[#A7F3D0] text-[#047857]'
                                }`}
                              >
                                {t('detail.toolResult')}
                                {tr.name ? `: ${tr.name}` : ''}
                                {tr.id ? ` (${tr.id})` : ''}
                              </div>
                              <div className="p-2.5">
                                <CollapsibleText content={tr.content} maxLines={8} />
                              </div>
                            </div>
                          ))}
                        </div>
                      </div>
                    ))}
                  </div>
                )}

                {/* Assistant Output Section */}
                <div className="space-y-2.5">
                  <div className="flex items-center justify-between">
                    <h3 className="text-xs font-semibold text-[#5A6577]">{t('detail.assistantOutput')}</h3>
                    {parsedResp.text && (
                      <button
                        type="button"
                        onClick={() => copyText('out', parsedResp.text)}
                        className="inline-flex items-center gap-1 text-xs text-[#5A6577] hover:text-[#121826]"
                      >
                        {copied === 'out' ? <Check className="w-3.5 h-3.5 text-[#047857]" /> : <Copy className="w-3.5 h-3.5" />}
                        {copied === 'out' ? t('detail.copied') : t('detail.copy')}
                      </button>
                    )}
                  </div>

                  {parsedResp.thinking && (
                    <div className="border border-[#DDD6FE] rounded-md overflow-hidden bg-[#F5F3FF]/60">
                      <button
                        type="button"
                        onClick={() => setShowThinking((v) => !v)}
                        className="w-full px-3 py-1.5 bg-[#F5F3FF] flex items-center gap-2 text-xs font-medium text-[#5B21B6]"
                      >
                        {showThinking ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronRight className="w-3.5 h-3.5" />}
                        <Brain className="w-3.5 h-3.5" />
                        {t('detail.thinking')}
                      </button>
                      {showThinking && (
                        <pre className="p-3 text-xs whitespace-pre-wrap break-words font-mono text-[#4C1D95] border-t border-[#DDD6FE]">
                          {parsedResp.thinking}
                        </pre>
                      )}
                    </div>
                  )}

                  {parsedResp.toolCalls.length > 0 && (
                    <div className="space-y-2">
                      <div className="text-xs font-medium text-[#1D4ED8]">
                        {t('detail.toolCalls', { count: parsedResp.toolCalls.length })}
                      </div>
                      {parsedResp.toolCalls.map((tc, idx) => (
                        <div key={idx} className="border border-[#BFDBFE] rounded-md overflow-hidden bg-white">
                          <div className="px-3 py-1.5 bg-[#EFF6FF] border-b border-[#BFDBFE] flex items-center justify-between text-xs font-mono">
                            <span className="font-semibold text-[#1D4ED8] inline-flex items-center gap-1.5">
                              <Wrench className="w-3.5 h-3.5" /> {tc.name}
                              {tc.id && <span className="text-[11px] font-normal text-[#5A6577]">({tc.id})</span>}
                            </span>
                            <button
                              type="button"
                              onClick={() => copyText(`resp-tc-${idx}`, tc.args)}
                              className="inline-flex items-center gap-1 text-[11px] text-[#5A6577] hover:text-[#121826]"
                            >
                              {copied === `resp-tc-${idx}` ? <Check className="w-3 h-3 text-[#047857]" /> : <Copy className="w-3 h-3" />}
                              {copied === `resp-tc-${idx}` ? t('detail.copied') : t('detail.copy')}
                            </button>
                          </div>
                          <pre className="p-3 text-xs font-mono whitespace-pre-wrap break-words text-[#121826] max-h-72 overflow-y-auto">
                            {tc.args}
                          </pre>
                        </div>
                      ))}
                    </div>
                  )}

                  <div className="border border-[#E2E6EC] rounded-md bg-[#F6F7F9]/50 p-3">
                    {parsedResp.text ? (
                      <RichCodeText
                        text={parsedResp.text}
                        copiedKey={copied}
                        onCopy={copyText}
                        copyPrefix="assistant-out"
                      />
                    ) : parsedResp.toolCalls.length === 0 ? (
                      <span className="text-xs font-mono text-[#5A6577]">
                        {t('detail.noOutput')}
                      </span>
                    ) : null}
                  </div>
                </div>
              </div>
            )}

            {tab === 'request' && (
              <div className="space-y-2">
                <div className="flex items-center justify-between">
                  <div className="inline-flex rounded-md border border-[#E2E6EC] bg-[#F6F7F9] p-0.5 text-xs">
                    <button
                      type="button"
                      onClick={() => setReqFormat('formatted')}
                      className={`px-2.5 py-1 rounded font-medium ${
                        reqFormat === 'formatted' ? 'bg-white text-[#121826] shadow-xs' : 'text-[#5A6577]'
                      }`}
                    >
                      {t('detail.formatted')}
                    </button>
                    <button
                      type="button"
                      onClick={() => setReqFormat('raw')}
                      className={`px-2.5 py-1 rounded font-medium ${
                        reqFormat === 'raw' ? 'bg-white text-[#121826] shadow-xs' : 'text-[#5A6577]'
                      }`}
                    >
                      {t('detail.raw')}
                    </button>
                  </div>
                  <button
                    type="button"
                    onClick={() => copyText('req', prettyJSON(detail.request_body))}
                    className="inline-flex items-center gap-1 text-xs text-[#5A6577] hover:text-[#121826]"
                  >
                    {copied === 'req' ? <Check className="w-3.5 h-3.5 text-[#047857]" /> : <Copy className="w-3.5 h-3.5" />}
                    {copied === 'req' ? t('detail.copied') : t('detail.copyJson')}
                  </button>
                </div>
                <pre className="p-3.5 rounded-md border border-[#E2E6EC] bg-[#F6F7F9] text-xs font-mono whitespace-pre-wrap break-words text-[#121826]">
                  {reqFormat === 'formatted' ? (
                    <HighlightedJSON text={detail.request_body} />
                  ) : (
                    detail.request_body || '(empty body)'
                  )}
                </pre>
              </div>
            )}

            {tab === 'response' && (
              <div className="space-y-2">
                <div className="flex items-center justify-between">
                  <div className="inline-flex rounded-md border border-[#E2E6EC] bg-[#F6F7F9] p-0.5 text-xs">
                    <button
                      type="button"
                      onClick={() => setRespMode('parsed')}
                      className={`px-2.5 py-1 rounded font-medium ${
                        respMode === 'parsed' ? 'bg-white text-[#121826] shadow-xs' : 'text-[#5A6577]'
                      }`}
                    >
                      {detail.is_stream
                        ? t('detail.parsedSse', { count: sseFrames.length })
                        : t('detail.formatted')}
                    </button>
                    <button
                      type="button"
                      onClick={() => setRespMode('raw')}
                      className={`px-2.5 py-1 rounded font-medium ${
                        respMode === 'raw' ? 'bg-white text-[#121826] shadow-xs' : 'text-[#5A6577]'
                      }`}
                    >
                      {detail.is_stream ? t('detail.rawSse') : t('detail.raw')}
                    </button>
                  </div>

                  <button
                    type="button"
                    onClick={() =>
                      copyText(
                        'resp',
                        detail.is_stream ? detail.response_body : prettyJSON(detail.response_body),
                      )
                    }
                    className="inline-flex items-center gap-1 text-xs text-[#5A6577] hover:text-[#121826]"
                  >
                    {copied === 'resp' ? <Check className="w-3.5 h-3.5 text-[#047857]" /> : <Copy className="w-3.5 h-3.5" />}
                    {copied === 'resp' ? t('detail.copied') : t('detail.copy')}
                  </button>
                </div>

                {detail.is_stream && respMode === 'parsed' && sseFrames.length > 0 ? (
                  <div className="space-y-2">
                    {sseFrames.map((f) => (
                      <div key={f.index} className="border border-[#E2E6EC] rounded-md overflow-hidden">
                        <div className="px-3 py-1 bg-[#F6F7F9] border-b border-[#E2E6EC] flex items-center justify-between text-[11px] font-mono">
                          <span className="text-[#5A6577]">#{f.index}</span>
                          <span
                            className={`px-1.5 py-0.5 rounded ${
                              f.isDone
                                ? 'bg-[#ECFDF5] text-[#047857]'
                                : 'bg-[#EFF6FF] text-[#1D4ED8]'
                            }`}
                          >
                            {f.isDone ? 'DONE' : f.event}
                          </span>
                        </div>
                        <pre className="p-2.5 text-xs font-mono whitespace-pre-wrap break-words bg-white text-[#121826]">
                          {f.isDone ? '[DONE]' : <HighlightedJSON text={f.data} />}
                        </pre>
                      </div>
                    ))}
                  </div>
                ) : (
                  <pre className="p-3.5 rounded-md border border-[#E2E6EC] bg-[#F6F7F9] text-xs font-mono whitespace-pre-wrap break-words text-[#121826]">
                    {!detail.is_stream && respMode === 'parsed' ? (
                      <HighlightedJSON text={detail.response_body} />
                    ) : (
                      detail.response_body || '(empty response)'
                    )}
                  </pre>
                )}
              </div>
            )}

            {tab === 'headers' && (
              <div className="space-y-5">
                <div>
                  <h3 className="text-xs font-semibold text-[#5A6577] mb-2">{t('detail.metadata')}</h3>
                  <div className="border border-[#E2E6EC] rounded-md overflow-hidden">
                    <table className="w-full text-xs">
                      <tbody className="divide-y divide-[#E2E6EC] font-mono">
                        <tr>
                          <td className="py-1.5 px-3 bg-[#F6F7F9] text-[#121826] w-1/3">Model</td>
                          <td className="py-1.5 px-3 text-[#5A6577]">{detail.model || '—'}</td>
                        </tr>
                        <tr>
                          <td className="py-1.5 px-3 bg-[#F6F7F9] text-[#121826]">Provider</td>
                          <td className="py-1.5 px-3 text-[#5A6577]">{detail.provider || '—'}</td>
                        </tr>
                        <tr>
                          <td className="py-1.5 px-3 bg-[#F6F7F9] text-[#121826]">Auth ID</td>
                          <td className="py-1.5 px-3 text-[#5A6577]">{detail.auth_id || '—'}</td>
                        </tr>
                        <tr>
                          <td className="py-1.5 px-3 bg-[#F6F7F9] text-[#121826]">API Key</td>
                          <td className="py-1.5 px-3 text-[#5A6577]">{detail.api_key_masked || '—'}</td>
                        </tr>
                      </tbody>
                    </table>
                  </div>
                </div>

                <div>
                  <h3 className="text-xs font-semibold text-[#5A6577] mb-2">{t('detail.reqHeaders')}</h3>
                  <div className="border border-[#E2E6EC] rounded-md overflow-hidden">
                    {reqHeaders.length === 0 ? (
                      <div className="p-3 text-xs text-[#5A6577]">{t('detail.noHeaders')}</div>
                    ) : (
                      <table className="w-full text-xs">
                        <tbody className="divide-y divide-[#E2E6EC]">
                          {reqHeaders.map(([k, v]) => (
                            <tr key={k}>
                              <td className="py-1.5 px-3 font-mono font-medium text-[#121826] bg-[#F6F7F9] w-1/3">{k}</td>
                              <td className="py-1.5 px-3 font-mono text-[#5A6577] break-all">{v}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    )}
                  </div>
                </div>

                <div>
                  <h3 className="text-xs font-semibold text-[#5A6577] mb-2">{t('detail.respHeaders')}</h3>
                  <div className="border border-[#E2E6EC] rounded-md overflow-hidden">
                    {respHeaders.length === 0 ? (
                      <div className="p-3 text-xs text-[#5A6577]">{t('detail.noHeaders')}</div>
                    ) : (
                      <table className="w-full text-xs">
                        <tbody className="divide-y divide-[#E2E6EC]">
                          {respHeaders.map(([k, v]) => (
                            <tr key={k}>
                              <td className="py-1.5 px-3 font-mono font-medium text-[#121826] bg-[#F6F7F9] w-1/3">{k}</td>
                              <td className="py-1.5 px-3 font-mono text-[#5A6577] break-all">{v}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    )}
                  </div>
                </div>
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
