import { answerBlocks, firstSentenceEnd, plainInline } from "$lib/answerblocks";
import { linkify, type RichBlock } from "$lib/ssh";

export type AnswerSection = {
  title: string;
  body: RichBlock[];
  count: number;
  expanded: boolean;
};

// Use the same display-only parsing as agent conversations. Headings control
// only the initial disclosure state, never the meaning or status of a report.
export function answerSections(text: string): AnswerSection[] {
  const sections:AnswerSection[]=[];
  const compact = text.length>900;
  for (const block of answerBlocks(text.replaceAll("\r\n","\n"))) {
    if (block.kind==="heading") {
      const title=plainInline(block.text);
      const priority=/\b(priority|priorities|next steps?|decisions?|actions?|questions?|blockers?|what to do|prioritäten|entscheidungen|fragen|nächste schritte)\b/i.test(title);
      sections.push({title,body:[],count:0,expanded:!compact || priority || !sections.length});
      continue;
    }
    if (!sections.length) sections.push({title:"",body:[],count:0,expanded:true});
    const section=sections[sections.length-1];
    if (block.kind==="question" || (block.kind==="callout" && (block.action || block.tone==="bad" || block.tone==="warn"))) section.expanded=true;
    if (block.kind==="ul" || block.kind==="ol") section.count+=block.items.length;
    if (block.kind==="ledger" || block.kind==="table") section.count+=block.rows.length;
    section.body.push(block);
  }
  return sections;
}

// The excerpt is for reading only. Drafts and Linear previews always receive
// the complete original fields, including newlines, links and code.
export function taskExcerpt(text:string) {
  const flat=text.trim();
  if (flat.length<=185 && !flat.includes("\n")) return "";
  const stop=firstSentenceEnd(flat);
  const piece=stop>0 && stop<=185 ? flat.slice(0,stop)
    : Array.from(flat).slice(0,170).join("").replace(/\s+\S*$/,"").trimEnd();
  return shortText(piece)+(stop>0 && stop<=185 ? "" : "…");
}

export function shortText(text:string) {
  return linkify(plainInline(text)).map(p=>p.url ? linkHost(p.text) || p.text : p.text).join("");
}

export function linkHost(href:string):string {
  try {
    const url=new URL(href);
    if (!/^https?:$/.test(url.protocol) || url.username || url.password) return "";
    return url.host;
  } catch {
    return "";
  }
}
