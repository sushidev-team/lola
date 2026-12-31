import MarkdownIt from "markdown-it";
import { Schema, Slice, type Node } from "prosemirror-model";
import { defaultMarkdownParser, defaultMarkdownSerializer, MarkdownParser, schema as commonmark } from "prosemirror-markdown";
import { EditorState, type Command } from "prosemirror-state";
import { baseKeymap, setBlockType, toggleMark, chainCommands, lift, wrapIn, exitCode } from "prosemirror-commands";
import { wrapInList, splitListItem, liftListItem, sinkListItem } from "prosemirror-schema-list";
import { keymap } from "prosemirror-keymap";
import { history, undo, redo } from "prosemirror-history";
import { inputRules, wrappingInputRule, textblockTypeInputRule, undoInputRule } from "prosemirror-inputrules";

// Manager output, clipboard data and links are untrusted. Only render the
// document schema. The webview never receives HTML, a navigable href or a src.
const schema = new Schema({
  nodes: commonmark.spec.nodes.remove("image").update("heading",{...commonmark.nodes.heading.spec,content:"text*"}),
  marks: commonmark.spec.marks.update("link",{
    ...commonmark.marks.link.spec,
    toDOM(mark) { return ["span",{"data-url":String(mark.attrs.href)},0]; },
  }),
});
const markdown = MarkdownIt("commonmark",{html:false}).disable("image");
const { image: _image, ...tokens } = defaultMarkdownParser.tokens;
const parser = new MarkdownParser(schema,markdown,tokens);
const { nodes, marks } = schema;

export function parseDocument(text:string) {
  return parser.parse(text);
}
export function serializeDocument(doc:Node) {
  return defaultMarkdownSerializer.serialize(doc);
}

function ancestor(state:EditorState,type:string) {
  const pos = state.selection.$from;
  for (let depth=pos.depth; depth>0; depth--) {
    if (pos.node(depth).type.name===type) return depth;
  }
  return 0;
}

function list(type:"bullet_list"|"ordered_list"):Command {
  return (state,dispatch,view)=>{
    if (ancestor(state,type)) return liftListItem(nodes.list_item)(state,dispatch,view);
    const depth = ancestor(state,type==="bullet_list" ? "ordered_list":"bullet_list");
    if (!depth) return wrapInList(nodes[type],{tight:true})(state,dispatch,view);
    dispatch?.(state.tr.setNodeMarkup(state.selection.$from.before(depth),nodes[type],{tight:true}));
    return true;
  };
}

export const bold = toggleMark(marks.strong);

export const formatting = [
  { type:"strong", label:"Bold", icon:"bold", command:bold },
  { type:"em", label:"Italic", icon:"italic", command:toggleMark(marks.em) },
  { type:"code", label:"Inline code", icon:"code", command:toggleMark(marks.code) },
  { type:"heading", label:"Heading", icon:"heading-2", command:((s,d,v)=>(
    ancestor(s,"heading") ? setBlockType(nodes.paragraph) : setBlockType(nodes.heading,{level:2}))(s,d,v)) as Command },
  { type:"bullet_list", label:"Bulleted list", icon:"list", command:list("bullet_list") },
  { type:"ordered_list", label:"Numbered list", icon:"list-ordered", command:list("ordered_list") },
  { type:"blockquote", label:"Quote", icon:"text-quote", command:((s,d,v)=>(
    ancestor(s,"blockquote") ? lift : wrapIn(nodes.blockquote))(s,d,v)) as Command },
] as const;

export function activeFormats(state:EditorState) {
  const {from,to} = state.selection;
  return formatting.filter(({type})=>marks[type]
    ? state.doc.rangeHasMark(from,to,marks[type]) : ancestor(state,type)>0).map(f=>f.type);
}

export function documentState(text:string) {
  const listItem = nodes.list_item;
  return EditorState.create({
    doc:parseDocument(text),
    plugins:[
      history(),
      inputRules({rules:[
        wrappingInputRule(/^\s*([-*+])\s$/,nodes.bullet_list,{tight:true}),
        wrappingInputRule(/^(\d+)\.\s$/,nodes.ordered_list,m=>({order:Number(m[1]),tight:true})),
        wrappingInputRule(/^>\s$/,nodes.blockquote),
        textblockTypeInputRule(/^(#{1,3})\s$/,nodes.heading,m=>({level:m[1].length})),
        textblockTypeInputRule(/^`{3}$/,nodes.code_block),
      ]}),
      keymap({
        "Mod-z":undo, "Shift-Mod-z":redo, "Mod-y":redo,
        "Mod-b":bold, "Mod-i":toggleMark(marks.em), "Mod-e":toggleMark(marks.code),
        "Mod-Shift-7":list("ordered_list"), "Mod-Shift-8":list("bullet_list"),
        "Enter":splitListItem(listItem), "Tab":sinkListItem(listItem), "Shift-Tab":liftListItem(listItem),
        "Backspace":undoInputRule,
        "Shift-Enter":chainCommands(exitCode,(state,dispatch)=>{
          dispatch?.(state.tr.replaceSelectionWith(nodes.hard_break.create()).scrollIntoView());
          return true;
        }),
      }),
      keymap(baseKeymap),
    ],
  });
}

// Never parse clipboard HTML, even in a detached DOM. Keep pasted source
// literal inside code blocks and make Markdown lists and headings editable.
export function pasteText(text:string,state:EditorState) {
  if (!text) return state.tr;
  if (state.selection.$from.parent.type.spec.code) return state.tr.insertText(text);
  return state.tr.replaceSelection(Slice.maxOpen(parseDocument(text).content));
}
