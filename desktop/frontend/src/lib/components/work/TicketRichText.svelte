<script lang="ts">
  import { onMount, untrack } from "svelte";
  import { EditorView } from "prosemirror-view";
  import "prosemirror-view/style/prosemirror.css";
  import { store } from "$lib/store.svelte";
  import { work } from "$lib/work.svelte";
  import { bold, documentState, serializeDocument, formatting, activeFormats, pasteText } from "./ticketMarkdown";
  import { ticketText } from "./ticketDetail";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";

  let { label, placeholder, value, criteria=false, change }: {
    label:string; placeholder:string; value:string; criteria?:boolean; change:(value:string)=>void;
  } = $props();

  let host:HTMLDivElement;
  let editor:EditorView;
  let lastValue = "";
  let original = "";
  let originalMarkdown = "";
  let empty = $state(false);
  let selection = $state<{top:number;left:number;active:ReturnType<typeof activeFormats>}>();

  // Only reflow a saved document on load. Re-parsing our own writes while
  // typing would reset selection, composition and each field's undo stack.
  function load(text:string) {
    original = lastValue = text;
    const state = documentState(ticketText(text,criteria));
    originalMarkdown = serializeDocument(state.doc);
    empty = !state.doc.textContent && !originalMarkdown.trim();
    return state;
  }

  function toolbar() {
    selection = undefined;
    if (!editor?.hasFocus() || editor.state.selection.empty) return;
    const {from,to} = editor.state.selection;
    const bounds = host.getBoundingClientRect();
    if (!bounds.width) return;
    const start = editor.coordsAtPos(from);
    const end = editor.coordsAtPos(to);
    const center = end.top===start.top ? (start.left+end.right)/2 : start.left+75;
    const pane = host.closest("[data-work-messages]")?.getBoundingClientRect();
    const above = start.top - 46;
    const top = pane && above < pane.top && end.bottom+46 <= pane.bottom ? end.bottom+8 : above;
    selection = {top:top-bounds.top,left:center-bounds.left,active:activeFormats(editor.state)};
  }

  onMount(()=>{
    editor = new EditorView(host,{
      state:load(value),
      attributes:{"role":"textbox","aria-label":label,"aria-multiline":"true","aria-placeholder":placeholder},
      dispatchTransaction(tr) {
        const next = editor.state.apply(tr);
        editor.updateState(next);
        if (tr.docChanged) {
          const text = serializeDocument(next.doc);
          empty = !text;
          lastValue = text===originalMarkdown ? original : text;
          change(lastValue);
        }
        toolbar();
      },
      handleDOMEvents:{
        paste(view,e) {
          e.preventDefault();
          const text = e.clipboardData?.getData("text/plain");
          if (text) view.dispatch(pasteText(text,view.state).scrollIntoView());
          return true;
        },
        drop(_,e) { e.preventDefault(); return true; },
        blur() { selection = undefined; return false; },
      },
      handleClick(_,__,event) {
        const url = (event.target as Element)?.closest<HTMLElement>("[data-url]")?.dataset.url;
        if (!url || !/^https?:\/\//i.test(url) || !(event.metaKey || event.ctrlKey)) return false;
        event.preventDefault();
        void store.openURL(url);
        return true;
      },
    });
    work.boldInEditor.set(editor.dom,()=>bold(editor.state,editor.dispatch,editor));
    const pane = host.closest("[data-work-messages]");
    pane?.addEventListener("scroll",toolbar);
    const resize = typeof ResizeObserver !== "undefined" ? new ResizeObserver(()=>toolbar()) : undefined;
    resize?.observe(host);
    return ()=>{
      work.boldInEditor.delete(editor.dom);
      pane?.removeEventListener("scroll",toolbar);
      resize?.disconnect();
      editor.destroy();
    };
  });

  $effect(()=>{
    const text = value;
    untrack(()=>{
      if (editor && text !== lastValue) {
        selection = undefined;
        editor.updateState(load(text));
      }
    });
  });
</script>

<div class="field relative min-w-0 text-prose" class:criteria>
  <div bind:this={host}></div>
  {#if empty}<span class="pointer-events-none absolute top-0 left-0 text-faint" aria-hidden="true">{placeholder}</span>{/if}
  {#if selection}
    <div role="group" aria-label="Format selected text"
      class="tools absolute z-10 inline-flex max-w-full items-center gap-0.5 overflow-x-auto rounded-lg border border-edge bg-panel p-1 shadow-lg"
      style:top={selection.top+"px"} style:left={"clamp(min(50%, 111px), "+selection.left+"px, max(50%, 100% - 111px))"}>
      {#each formatting as action}
        {#if action.type==="heading"}<span class="mx-0.5 h-4 w-px shrink-0 bg-edge"></span>{/if}
        <Button size="sm" icon aria-label={action.label} title={action.label}
          selected={selection.active.includes(action.type)} aria-pressed={selection.active.includes(action.type)}
          onmousedown={e=>e.preventDefault()} onclick={()=>{ action.command(editor.state,editor.dispatch,editor); editor.focus(); }}>
          <Icon name={action.icon} size={15}/>
        </Button>
      {/each}
    </div>
  {/if}
</div>

<style>
  .tools { transform:translateX(-50%); }
  .field :global(.ProseMirror) {
    -webkit-user-select:text; user-select:text; cursor:text; caret-color:var(--color-accent);
    outline:none; overflow-wrap:anywhere; min-height:22px;
  }
  .field :global(.ProseMirror > * + *), .field :global(.ProseMirror li > * + *) { margin-top:10px; }
  .field :global(.ProseMirror :is(h1,h2,h3,h4,h5,h6)) { font-weight:600; font-size:var(--text-lg); }
  .field :global(.ProseMirror :is(ul,ol)) { padding-left:1.55em; }
  .field :global(.ProseMirror ul) { list-style:disc; }
  .field :global(.ProseMirror ol) { list-style:decimal; }
  .field :global(.ProseMirror li) { padding-left:.2em; }
  .field :global(.ProseMirror li + li) { margin-top:8px; }
  .field.criteria { line-height:1.5; }
  .field.criteria :global(.ProseMirror li + li) { margin-top:4px; }
  .field.criteria :global(.ProseMirror :is(ul,ol)) { padding-left:1.4em; }
  .field :global(.ProseMirror li::marker) { color:var(--color-accent-ink); font-weight:600; }
  .field :global(.ProseMirror blockquote) { border-left:2px solid var(--color-edge); padding-left:12px; color:var(--color-ink-2); }
  .field :global(.ProseMirror code) { font-family:var(--font-mono); background:var(--color-sel); font-size:.92em; border-radius:4px; padding:1px 4px; }
  .field :global(.ProseMirror pre) { border-radius:6px; background:var(--color-panel); padding:10px 12px; }
  .field :global(.ProseMirror pre code) { padding:0; background:none; }
  .field :global(.ProseMirror [data-url]) { color:var(--color-info); text-decoration:underline; text-underline-offset:3px; }
</style>
