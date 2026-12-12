import { PreviewService } from "@bindings/desktop";
import type { OpenPreviewTab } from "./preview.svelte";
import { byteLength, SSH_MAX_SAY_BYTES } from "./ssh";

export interface PreviewSelection {
  path: string;
  selector: string;
  text: string;
}

interface Exchange {
  question: string;
  path: string;
  selection?: PreviewSelection;
  answer?: string;
}

export interface PreviewChat {
  draft: string;
  turns: Exchange[];
  pending: boolean;
  error: string;
  selection?: PreviewSelection;
}

export function previewHandoff(tab: OpenPreviewTab): string {
  const { turns, draft, selection } = tab.chat;
  const header = "Continue this Preview Quick Chat in the coding session.";
  const omitted = "[Earlier exchanges omitted to fit the conversation.]";
  const blocks: string[] = [];
  let bytes = byteLength(header + omitted + "\n\n");
  function formatTurn(turn: Exchange) {
    const element = turn.selection;
    return [
      `Page: ${turn.path || "/"}`,
      element && `Selected element: ${element.selector}\n${element.text}`,
      `You: ${turn.question}`,
      turn.answer && `Quick Chat: ${turn.answer}`,
    ].filter(Boolean).join("\n");
  }
  if (draft.trim()) {
    const followup = formatTurn({ question: draft.trim(), selection, path: selection?.path ?? (tab.currentURL ? new URL(tab.currentURL).pathname : "") });
    blocks.push(followup);
    bytes += byteLength(followup) + 2;
  }
  for (let i = turns.length - 1; i >= 0; i--) {
    const block = formatTurn(turns[i]);
    bytes += byteLength(block) + 2;
    if (bytes > SSH_MAX_SAY_BYTES) {
      blocks.push(omitted);
      break;
    }
    blocks.push(block);
  }
  // Only existing composer attachments may contain its invisible token delimiters.
  return [header, ...blocks.reverse()].join("\n\n").replaceAll("\u2060", "");
}

export async function askPreviewQuestion(tab: OpenPreviewTab, canHandoff: boolean) {
  const chat = tab.chat;
  const question = chat.draft.trim();
  if (!question || chat.pending) return;
  const path = chat.selection?.path ?? (tab.currentURL ? new URL(tab.currentURL).pathname : "");
  const exchange: Exchange = { question, path, selection: chat.selection };
  const history = chat.turns.slice(-6).map(turn => ({
    ...turn, question: turn.question.slice(0, 1000), answer: turn.answer?.slice(0, 1500),
  }));
  chat.pending = true;
  chat.error = "";
  chat.turns.push(exchange);
  try {
    // Send only the origin for matching against the daemon's dev servers.
    const origin = !tab.request.external && tab.currentURL ? new URL(tab.currentURL).origin : undefined;
    const answer = await PreviewService.AskQuestion(tab.request.sessionId, question, JSON.stringify({
      origin, canHandoff, path, title: (tab.documentTitle || tab.title).slice(0, 300), selection: chat.selection, history,
    }));
    chat.turns[chat.turns.length - 1].answer = answer;
    chat.draft = "";
    chat.selection = undefined;
  } catch (error) {
    chat.turns.pop();
    chat.error = String(error);
  } finally {
    chat.pending = false;
  }
}
