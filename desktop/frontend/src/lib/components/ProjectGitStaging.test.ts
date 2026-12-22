import { tick } from 'svelte';
import { beforeEach, afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, within, waitFor } from '@testing-library/svelte';
import ProjectGitStaging from './ProjectGitStaging.svelte';
import { ProjectGitState } from '$lib/projectgit.svelte';
import { confirm } from '$lib/confirm.svelte';
import type { GitSnapshot } from '$lib/projectgit';
const api = vi.hoisted(() => ({ PrepareAICommit: vi.fn(), AcceptAICommitExclusions: vi.fn(), StartAICommit: vi.fn(), AICommitStatus: vi.fn(), CancelAICommit: vi.fn(), DraftCommitMessage: vi.fn(), PrepareDiscard: vi.fn(), DiscardUnstaged: vi.fn(), PrepareDiscardPaths: vi.fn(), DiscardPaths: vi.fn(), Snapshot: vi.fn(), Identities: vi.fn(), Commit: vi.fn(), Amend: vi.fn(), AmendNeedsConfirmation: vi.fn(), LastCommitMessage: vi.fn() }));
vi.mock('@bindings/desktop', () => ({ ProjectGitService: api }));
const head = 'a'.repeat(40);
function snapshot(): GitSnapshot { return { path:'/repo',branch:'main',head,upstream:'origin/main',refs:[],remotes:[],commits:[],worktrees:[],hasMore:false,signing:{enabled:true,format:'ssh',key:''}, files:[{path:'src/app.ts',oldPath:'',index:'M',worktree:' ',untracked:false,conflict:false},{path:'src/new.ts',oldPath:'',index:'?',worktree:'?',untracked:true,conflict:false}] }; }
function setup(files?: GitSnapshot['files']) { const git=new ProjectGitState('lola','');git.snapshot={...snapshot(), ...(files ? {files} : {})}; const oninspect=vi.fn(),onact=vi.fn(),oncommitted=vi.fn();const view=render(ProjectGitStaging,{git,oninspect,onact,oncommitted});return {git,oninspect,onact,oncommitted,view}; }
beforeEach(()=>{localStorage.clear();confirm.cancel();Object.values(api).forEach(f=>f.mockReset());api.AmendNeedsConfirmation.mockResolvedValue(true);api.Snapshot.mockResolvedValue(snapshot());api.Identities.mockResolvedValue({authors:{}});});
afterEach(()=>{cleanup();vi.useRealTimers();});
describe('Project Git staging',()=>{
 it.each(['Commit subject', 'Commit body'])('commits with Command+Enter from %s when the draft is ready', async (label) => {
   setup();
   const field = screen.getByLabelText(label);
   const shortcut = { key: 'Enter', metaKey: true };
   await fireEvent.keyDown(field, shortcut);
   expect(api.Commit).not.toHaveBeenCalled();

   await fireEvent.input(screen.getByLabelText('Commit subject'), { target: { value: 'fix: spacing' } });
   await fireEvent.keyDown(field, { ...shortcut, repeat: true });
   expect(api.Commit).not.toHaveBeenCalled();
   await fireEvent.keyDown(field, shortcut);
   expect(api.Commit).toHaveBeenCalledTimes(1);
   expect(api.Commit).toHaveBeenCalledWith('lola', '', 'fix: spacing');
 });
 it('amends a local commit directly without showing a confirmation',async()=>{
   api.AmendNeedsConfirmation.mockResolvedValue(false);
   const {git,oncommitted}=setup();git.subject='fix: local';await git.setAmend(true);
   await fireEvent.click(screen.getByRole('button',{name:'Amend 1 file'}));
   await waitFor(()=>expect(oncommitted).toHaveBeenCalledOnce());
   expect(api.AmendNeedsConfirmation).toHaveBeenCalledWith('lola','',head);
   expect(confirm.request).toBeNull();expect(api.Amend).toHaveBeenCalledWith('lola','','fix: local',head);
 });
 it('does not treat a failed publication check as local or apply a stale result',async()=>{
   const {git}=setup();git.subject='fix: draft';await git.setAmend(true);
   api.AmendNeedsConfirmation.mockRejectedValueOnce(new Error('Cannot read remote refs'));
   await fireEvent.click(screen.getByRole('button',{name:'Amend 1 file'}));
   await waitFor(()=>expect(git.error).toContain('Cannot read remote refs'));
   expect(api.Amend).not.toHaveBeenCalled();expect(confirm.request).toBeNull();
   let finish!:(value:boolean)=>void;api.AmendNeedsConfirmation.mockReturnValueOnce(new Promise(resolve=>finish=resolve));
   await fireEvent.click(screen.getByRole('button',{name:'Amend 1 file'}));
   expect(screen.getByRole('button',{name:'Amend 1 file'})).toBeDisabled();
   git.message='edited during check';finish(false);
   await waitFor(()=>expect(git.error).toContain('changed'));expect(api.Amend).not.toHaveBeenCalled();expect(confirm.request).toBeNull();
 });

 it('discards a single unstaged file only after confirmation',async()=>{
   const {git}=setup();api.PrepareDiscardPaths.mockResolvedValue({token:'one',tracked:['src/partial.ts'],untracked:[]});
   const row=screen.getAllByRole('button',{name:/^Discard changes in /}).find(b=>b.getAttribute('aria-label')?.includes('src/'))!;
   const path=row.getAttribute('aria-label')!.replace('Discard changes in ','');
   await fireEvent.click(row);await waitFor(()=>expect(confirm.request).not.toBeNull());
   expect(api.PrepareDiscardPaths).toHaveBeenCalledWith('lola','',[path]);expect(api.DiscardPaths).not.toHaveBeenCalled();
   expect(confirm.request?.title).toBe('Discard unstaged changes?');
   confirm.accept();await waitFor(()=>expect(api.DiscardPaths).toHaveBeenCalledWith('lola','','one',[path]));await waitFor(()=>expect(git.busy).toBe(''));
   expect(api.DiscardUnstaged).not.toHaveBeenCalled();
 });
 it('previews discard, explains untracked deletion, and writes only after confirmation',async()=>{
   const {git}=setup();api.PrepareDiscard.mockResolvedValue({token:'reviewed-files',tracked:['src/partial.ts'],untracked:['src/new.ts']});
   const button=screen.getByRole('button',{name:'Discard all unstaged changes'});
   await fireEvent.click(button);await waitFor(()=>expect(confirm.request).not.toBeNull());
   expect(confirm.request?.fileGroups).toEqual([{files:['src/partial.ts'],stats:{}},{tag:'untracked',files:['src/new.ts'],stats:{}}]);expect(confirm.request?.detail).toContain('cannot be undone');
   expect(api.DiscardUnstaged).not.toHaveBeenCalled();confirm.cancel();expect(api.DiscardUnstaged).not.toHaveBeenCalled();
   await fireEvent.click(button);await waitFor(()=>expect(confirm.request).not.toBeNull());confirm.accept();
   await waitFor(()=>expect(api.DiscardUnstaged).toHaveBeenCalledWith('lola','','reviewed-files'));await waitFor(()=>expect(git.busy).toBe(''));
   expect(git.notice).toBe('Unstaged changes discarded.');
 });
 it('blocks discard for clean files, active recovery, and a busy repository',async()=>{
   const {git}=setup([]);const button=screen.getByRole('button',{name:'Discard all unstaged changes'});expect(button).toBeDisabled();
   git.snapshot=snapshot();git.snapshot.operation='rebase';await tick();expect(button).toBeDisabled();
   git.snapshot.operation='';git.busy='stage';await tick();expect(button).toBeDisabled();
 });
 it('keeps errors and drafts when discard is stale, and ignores confirmation after unmount',async()=>{
   const {git,view}=setup();git.subject='Keep my draft';api.PrepareDiscard.mockResolvedValue({token:'old',tracked:[],untracked:['src/new.ts']});api.DiscardUnstaged.mockRejectedValue(new Error('Files changed; confirm again'));
   await fireEvent.click(screen.getByRole('button',{name:'Discard all unstaged changes'}));await waitFor(()=>expect(confirm.request).not.toBeNull());confirm.accept();await waitFor(()=>expect(git.busy).toBe(''));
   expect(git.error).toContain('Files changed');expect(git.subject).toBe('Keep my draft');
   await fireEvent.click(screen.getByRole('button',{name:'Discard all unstaged changes'}));await waitFor(()=>expect(confirm.request).not.toBeNull());view.unmount();confirm.accept();expect(api.DiscardUnstaged).toHaveBeenCalledTimes(1);
 });
 it('lists folders before files at each level and stages the visible Shift-click range',async()=>{
   const paths=['README.md','src/a.ts','src/lib/z.ts','docs/guide.md','package.json'];
   const {onact}=setup(paths.map(path=>({path,oldPath:'',index:' ',worktree:'M',untracked:false,conflict:false})));
   const rows=within(screen.getByRole('region',{name:'Unstaged files'})).getAllByRole('button',{name:/^Inspect unstaged /});
   expect(rows.map(row=>row.getAttribute('data-file-path'))).toEqual(['docs/guide.md','src/lib/z.ts','src/a.ts','package.json','README.md']);
   await fireEvent.click(rows[0]);await fireEvent.click(rows[2],{shiftKey:true});
   await fireEvent.click(screen.getAllByRole('button',{name:'Stage 3 selected files'})[0]);
   expect(onact).toHaveBeenCalledWith('stage',['docs/guide.md','src/lib/z.ts','src/a.ts']);
 });
 it('fills an editable AI draft from staged files without committing, preserving edits made while waiting',async()=>{
   const {git}=setup();git.subject='feat:';
   let resolve!:(message:string)=>void;api.DraftCommitMessage.mockImplementation(()=>new Promise<string>(r=>resolve=r));
   const button=screen.getByRole('button',{name:'Generate commit message with AI'});await fireEvent.click(button);
   expect(button).toBeDisabled();expect(screen.getByRole('button',{name:'Commit 1 file'})).toBeDisabled();expect(api.Commit).not.toHaveBeenCalled();
   resolve('feat: improve staging\n\nKeep history visible while staging.');await waitFor(()=>expect(git.draftingMessage).toBe(false));
   expect(screen.getByLabelText('Commit subject')).toHaveValue('feat: improve staging');expect(screen.getByLabelText('Commit body')).toHaveValue('Keep history visible while staging.');
   await fireEvent.click(button);await fireEvent.input(screen.getByLabelText('Commit subject'),{target:{value:'My manual message'}});resolve('feat: ignored response');
   await waitFor(()=>expect(git.draftingMessage).toBe(false));expect(git.subject).toBe('My manual message');expect(screen.getByRole('alert')).toHaveTextContent('changed while drafting');expect(api.Commit).not.toHaveBeenCalled();
 });
 it('disables AI drafting without staged changes and preserves drafts on model failure',async()=>{
   const {git}=setup([]);const button=screen.getByRole('button',{name:'Generate commit message with AI'});expect(button).toBeDisabled();
   git.snapshot=snapshot();git.subject='Existing message';api.DraftCommitMessage.mockRejectedValue(new Error('Claude is not signed in'));await tick();await fireEvent.click(button);
   await waitFor(()=>expect(git.draftingMessage).toBe(false));expect(git.subject).toBe('Existing message');expect(screen.getByRole('alert')).toHaveTextContent('Claude is not signed in');
 });
 it('keeps filename hierarchy and preserves selection in the file context menu',async()=>{
   const {git,view,oninspect}=setup();const oncontextfile=vi.fn();
   await view.rerender({git,oninspect,onact:vi.fn(),oncommitted:vi.fn(),oncontextfile});
   const row=screen.getByRole('button',{name:'Inspect unstaged src/new.ts'});
   expect(row.querySelector('.directory')?.textContent).toBe('src');expect(row.querySelector('.basename')?.textContent).toBe('/new.ts');
   await fireEvent.contextMenu(row);expect(oncontextfile).toHaveBeenLastCalledWith(expect.objectContaining({path:'src/new.ts'}),false,['src/new.ts'],expect.any(MouseEvent));expect(oninspect).not.toHaveBeenCalled();
   await fireEvent.keyDown(row,{key:'F10',shiftKey:true});expect(oncontextfile).toHaveBeenCalledTimes(2);
 });
 it('keeps staging available but prevents a separate commit during operation recovery',async()=>{
   const {git}=setup();git.snapshot!.operation='cherry-pick';git.subject='existing draft';await tick();
   expect(screen.getByRole('button',{name:'Commit 1 file'})).toBeDisabled();expect(screen.getByRole('checkbox',{name:'Amend last commit'})).toBeDisabled();
   expect(screen.getByRole('button',{name:'Stage src/new.ts'})).toBeEnabled();expect(screen.queryByText(/Continue above/)).toBeNull();
 });
 it('keeps both staging groups visible and maps list and tree actions to exact paths',async()=>{
   const {onact,oninspect}=setup();
   expect(within(screen.getByRole('region',{name:'Staged files'})).getByRole('button',{name:'Inspect staged src/app.ts'})).toBeInTheDocument();
   await fireEvent.click(screen.getByRole('button',{name:'File tree view'}));
   expect(localStorage.getItem('lola.git.files.tree')).toBe('1');
   const folder=screen.getByRole('button',{name:'Unstaged folder src'});
   await fireEvent.click(folder);expect(folder).toHaveAttribute('aria-expanded','false');
   await fireEvent.click(folder);expect(folder).toHaveAttribute('aria-expanded','true');
   await fireEvent.click(screen.getByRole('button',{name:'Inspect unstaged src/new.ts'}));
   expect(oninspect).toHaveBeenCalledWith(expect.objectContaining({path:'src/new.ts'}),false);
   await fireEvent.click(screen.getByRole('button',{name:'Stage src/new.ts'}));expect(onact).toHaveBeenCalledWith('stage',['src/new.ts']);
 });
 it('joins subject and body and retains them when native signing fails',async()=>{
   const {git}=setup();api.Commit.mockRejectedValue(new Error('Signing cancelled'));
   await fireEvent.input(screen.getByLabelText('Commit subject'),{target:{value:'feat: compact Git'}});
   await fireEvent.input(screen.getByLabelText('Commit body'),{target:{value:'Keep staged files visible.\nSupport nested paths.'}});
   await fireEvent.click(screen.getByRole('button',{name:'Commit 1 file'}));
   await waitFor(()=>expect(git.busy).toBe(''));
   expect(api.Commit).toHaveBeenCalledWith('lola','','feat: compact Git\n\nKeep staged files visible.\nSupport nested paths.');
   expect(screen.getByLabelText('Commit body')).toHaveValue('Keep staged files visible.\nSupport nested paths.');
   expect(git.error).toContain('Signing cancelled');
 });
 it('confirms pushed commits with a primary button, pins HEAD and clears a successful draft',async()=>{
   const {git,oncommitted}=setup();
   await fireEvent.input(screen.getByLabelText('Commit subject'),{target:{value:'fix: corrected commit'}});
   await fireEvent.click(screen.getByRole('checkbox',{name:'Amend last commit'}));
   await fireEvent.click(screen.getByRole('button',{name:'Amend 1 file'}));
   await waitFor(()=>expect(confirm.request?.confirmVariant).toBe('primary'));
   expect(api.Amend).not.toHaveBeenCalled();expect(confirm.request?.body).toContain(head.slice(0,8));
   confirm.accept();await waitFor(()=>expect(oncommitted).toHaveBeenCalledOnce());
   expect(api.Amend).toHaveBeenCalledWith('lola','','fix: corrected commit',head);expect(git.message).toBe('');expect(git.amend).toBe(false);
 });
 it('does not amend after the checkout or message changes during confirmation',async()=>{
   const {git}=setup();git.subject='fix: draft';await git.setAmend(true);await tick();
   await fireEvent.click(screen.getByRole('button',{name:'Amend 1 file'}));
   await waitFor(()=>expect(confirm.request).not.toBeNull());
   git.snapshot={...snapshot(),head:'b'.repeat(40)};confirm.accept();
   expect(api.Amend).not.toHaveBeenCalled();expect(git.error).toContain('changed');expect(git.subject).toBe('fix: draft');
 });
 it('prefills the full last message for an empty amend draft without overwriting edits',async()=>{
   const {git}=setup();api.LastCommitMessage.mockResolvedValueOnce('fix: previous subject\n\nPrevious body.\n');
   await fireEvent.click(screen.getByRole('checkbox',{name:'Amend last commit'}));
   await waitFor(()=>expect(screen.getByLabelText('Commit body')).toHaveValue('Previous body.'));
   expect(api.LastCommitMessage).toHaveBeenCalledWith('lola','',head);
   expect(screen.getByLabelText('Commit subject')).toHaveValue('fix: previous subject');
   await fireEvent.click(screen.getByRole('checkbox',{name:/Amend last commit/}));
   await fireEvent.input(screen.getByLabelText('Commit subject'),{target:{value:'My revision'}});
   await fireEvent.click(screen.getByRole('checkbox',{name:'Amend last commit'}));
   expect(api.LastCommitMessage).toHaveBeenCalledTimes(1);expect(git.subject).toBe('My revision');
 });
 it('blocks a draft prefilled from the previous HEAD until amend is deliberately selected again',async()=>{
   const {git}=setup();api.LastCommitMessage.mockResolvedValueOnce('fix: previous subject\n\nPrevious body.\n');
   await fireEvent.click(screen.getByRole('checkbox',{name:'Amend last commit'}));
   await waitFor(()=>expect(screen.getByLabelText('Commit body')).toHaveValue('Previous body.'));
   expect(git.amendHead).toBe(head);
   const nextHead='b'.repeat(40);git.snapshot={...snapshot(),head:nextHead};await tick();
   expect(screen.getByRole('alert')).toHaveTextContent('HEAD changed');
   expect(screen.getByRole('button',{name:'Amend 1 file'})).toBeDisabled();
   await fireEvent.submit(screen.getByLabelText('Commit subject').closest('form')!);
   expect(confirm.request).toBeNull();expect(api.Amend).not.toHaveBeenCalled();
   expect(git.amendHead).toBe(head);expect(git.subject).toBe('fix: previous subject');
   await fireEvent.click(screen.getByRole('checkbox',{name:/Amend last commit/}));
   await fireEvent.input(screen.getByLabelText('Commit subject'),{target:{value:'Reviewed replacement message'}});
   await fireEvent.click(screen.getByRole('checkbox',{name:'Amend last commit'}));
   expect(git.amendHead).toBe(nextHead);expect(screen.queryByRole('alert')).not.toBeInTheDocument();
   await fireEvent.click(screen.getByRole('button',{name:'Amend 1 file'}));await waitFor(()=>expect(confirm.request).not.toBeNull());confirm.accept();
   await waitFor(()=>expect(api.Amend).toHaveBeenCalledWith('lola','','Reviewed replacement message\n\nPrevious body.',nextHead));
 });
 it('keeps checkout drafts isolated when the displayed checkout changes',async()=>{
   const {git,view}=setup();await fireEvent.input(screen.getByLabelText('Commit subject'),{target:{value:'Original checkout'}});
   const other=new ProjectGitState('lola','/repo/tree');other.snapshot=snapshot();
   await view.rerender({git:other});await fireEvent.input(screen.getByLabelText('Commit subject'),{target:{value:'Other checkout'}});
   await view.rerender({git});expect(screen.getByLabelText('Commit subject')).toHaveValue('Original checkout');
 });
 it('selects independent staged and unstaged ranges without staging until an action is clicked',async()=>{
   const files=['a.ts','b.ts','c.ts','d.ts'].map(path=>({path,oldPath:'',index:'M',worktree:'M',untracked:false,conflict:false}));
   const {onact,oninspect}=setup(files);
   const row=(path:string,staged=false)=>screen.getByRole('button',{name:`Inspect ${staged?'staged':'unstaged'} ${path}`});
   await fireEvent.click(row('a.ts'));await fireEvent.click(row('c.ts'),{shiftKey:true});
   for(const path of ['a.ts','b.ts','c.ts'])expect(row(path)).toHaveAttribute('aria-pressed','true');
   expect(row('d.ts')).toHaveAttribute('aria-pressed','false');expect(row('a.ts',true)).toHaveAttribute('aria-pressed','false');
   expect(oninspect).toHaveBeenCalledTimes(1);expect(onact).not.toHaveBeenCalled();
   await fireEvent.click(row('b.ts'),{metaKey:true});expect(row('b.ts')).toHaveAttribute('aria-pressed','false');
   await fireEvent.click(row('d.ts'),{ctrlKey:true});expect(row('d.ts')).toHaveAttribute('aria-pressed','true');
   const action=within(row('d.ts').parentElement!).getByRole('button',{name:'Stage 3 selected files'});
   expect(action).toHaveTextContent('Stage 3 files');await fireEvent.click(action);
   expect(onact).toHaveBeenLastCalledWith('stage',['a.ts','c.ts','d.ts']);
   await fireEvent.click(row('b.ts',true));await fireEvent.click(row('d.ts',true),{shiftKey:true});
   await fireEvent.click(within(row('b.ts',true).parentElement!).getByRole('button',{name:'Unstage 3 selected files'}));
   expect(onact).toHaveBeenLastCalledWith('unstage',['b.ts','c.ts','d.ts']);expect(row('a.ts')).toHaveAttribute('aria-pressed','true');
 });
 it('uses visible tree order for ranges, excluding collapsed folders and revealing selected actions on keyboard focus',async()=>{
   const files=['z.ts','beta/hidden.ts','alpha/c.ts','alpha/a.ts','gamma/d.ts'].map(path=>({path,oldPath:'',index:' ',worktree:'M',untracked:false,conflict:false}));
   const {onact}=setup(files);
   await fireEvent.click(screen.getByRole('button',{name:'File tree view'}));
   await fireEvent.click(screen.getByRole('button',{name:'Unstaged folder beta'}));
   const first=screen.getByRole('button',{name:'Inspect unstaged alpha/a.ts'});
   await fireEvent.click(first);await fireEvent.click(screen.getByRole('button',{name:'Inspect unstaged gamma/d.ts'}),{shiftKey:true});
   const group=screen.getByRole('region',{name:'Unstaged files'});
   await fireEvent.click(within(group).getAllByRole('button',{name:'Stage 3 selected files'})[0]);
   expect(onact).toHaveBeenCalledWith('stage',['alpha/a.ts','alpha/c.ts','gamma/d.ts']);
   first.focus();await fireEvent.keyDown(first,{key:'Escape'});expect(first).toHaveAttribute('aria-pressed','false');
   await fireEvent.keyDown(first,{key:' ',ctrlKey:true});expect(first).toHaveAttribute('aria-pressed','true');
   await fireEvent.keyDown(first,{key:'ArrowDown',shiftKey:true});
   expect(screen.getByRole('button',{name:'Inspect unstaged alpha/c.ts'})).toHaveFocus();
   expect(screen.getByRole('button',{name:'Inspect unstaged alpha/c.ts'})).toHaveAttribute('aria-pressed','true');
   expect(onact).toHaveBeenCalledTimes(1);
 });
 it('prunes disappeared paths after refresh and clears selection when switching worktrees',async()=>{
   const files=['a.ts','b.ts'].map(path=>({path,oldPath:'',index:' ',worktree:'M',untracked:false,conflict:false}));
   const {git,view,onact}=setup(files);
   await fireEvent.click(screen.getByRole('button',{name:'Inspect unstaged a.ts'}));
   await fireEvent.click(screen.getByRole('button',{name:'Inspect unstaged b.ts'}),{metaKey:true});
   git.snapshot={...snapshot(),files:[files[1]]};await tick();
   await fireEvent.click(screen.getByRole('button',{name:'Stage b.ts'}));expect(onact).toHaveBeenLastCalledWith('stage',['b.ts']);
   const other=new ProjectGitState('lola','/other');other.snapshot={...snapshot(),files:[files[1]]};await view.rerender({git:other});
   expect(screen.getByRole('button',{name:'Inspect unstaged b.ts'})).toHaveAttribute('aria-pressed','false');
   expect(screen.queryByRole('button',{name:'Stage 1 selected files'})).not.toBeInTheDocument();
 });
 it('moves signing status into a delayed keyboard tooltip without toggling amend',async()=>{
   vi.useFakeTimers();const {git}=setup();
   const signing=screen.getByRole('button',{name:'SSH signing enabled'});
   expect(screen.queryByText('SSH signing enabled')).not.toBeInTheDocument();expect(signing).not.toHaveAttribute('title');
   signing.focus();await fireEvent.focusIn(signing);await vi.advanceTimersByTimeAsync(499);
   expect(screen.queryByRole('tooltip')).not.toBeInTheDocument();await vi.advanceTimersByTimeAsync(1);
   expect(screen.getByRole('tooltip')).toHaveTextContent('SSH signing enabled');
   await fireEvent.click(signing);expect(git.amend).toBe(false);
 });

});

const planning = {id:'job-1',phase:'planning',completed:0,total:0,subject:'',stopping:false,done:false,error:''};
it('prints what still blocks the commit, and describes the button with it',async()=>{
 const {git}=setup();git.subject='';
 const button=await screen.findByRole('button',{name:/^Commit \d/});
 await waitFor(()=>expect(button).toHaveAccessibleDescription('Write a summary to commit.'));
 expect(screen.getByText('Write a summary to commit.')).toBeVisible();
});
describe('AI commit',()=>{
 it('confirms existing staged files before starting and keeps the draft',async()=>{
  const {git,oncommitted}=setup();git.subject='Keep my manual draft';
  api.PrepareAICommit.mockResolvedValue({token:'pinned',staged:1,files:2});
  api.StartAICommit.mockResolvedValue(planning);
  api.AICommitStatus.mockResolvedValue({...planning,phase:'complete',done:true,completed:2,total:2});
  await fireEvent.click(screen.getByRole('button',{name:'Plan commits with AI'}));
  await waitFor(()=>expect(confirm.request?.title).toBe('Include staged changes?'));
  expect(confirm.request?.detail).toContain('both staged and unstaged');
  expect(api.StartAICommit).not.toHaveBeenCalled();confirm.cancel();
  await fireEvent.click(screen.getByRole('button',{name:'Plan commits with AI'}));
  await waitFor(()=>expect(confirm.request).not.toBeNull());confirm.accept();
  await waitFor(()=>expect(oncommitted).toHaveBeenCalledOnce());
  expect(api.StartAICommit).toHaveBeenCalledWith('lola','','pinned',true);
  expect(git.subject).toBe('Keep my manual draft');expect(git.notice).toBe('Created 2 commits.');
 });
 it('shows the suggested exclusions and lets the user accept them',async()=>{
  const {git}=setup();
  api.StartAICommit.mockResolvedValue(planning);
  api.AICommitStatus.mockResolvedValue({...planning,phase:'review',total:1,excluded:[{path:'debug.log',reason:'Local debug output'}]});
  const done=git.commitWithAI('pinned',false);
  expect(await screen.findByText('debug.log')).toBeVisible();
  expect(screen.getByText(/Local debug output/)).toBeVisible();
  expect(api.AcceptAICommitExclusions).not.toHaveBeenCalled();
  await fireEvent.click(screen.getByRole('button',{name:'Create 1 commit'}));
  expect(api.AcceptAICommitExclusions).toHaveBeenCalledWith('job-1');
  api.AICommitStatus.mockResolvedValue({...planning,phase:'complete',done:true,completed:1,excluded:[{path:'debug.log',reason:'Local debug output'}]});
  await done;
  expect(git.notice).toContain('Left 1 file uncommitted');
 });
 it('locks the whole section and keeps Cancel reachable until cancellation finishes',async()=>{
  const {git,view}=setup([snapshot().files[1]]);
  api.PrepareAICommit.mockResolvedValue({token:'pinned',staged:0,files:1});
  api.StartAICommit.mockResolvedValue(planning);api.AICommitStatus.mockResolvedValue(planning);
  await fireEvent.click(screen.getByRole('button',{name:'Plan commits with AI'}));
  await waitFor(()=>expect(screen.getByRole('button',{name:'Cancel'})).toBeEnabled());
  expect(confirm.request).toBeNull();expect(api.StartAICommit).toHaveBeenCalledWith('lola','','pinned',false);
  expect(view.container.querySelector('.staging-panel')).toHaveAttribute('aria-busy','true');
  expect(view.container.querySelector('.staging-files')).toHaveProperty('inert',true);
  expect(view.container.querySelector('.commit-composer')).toHaveProperty('inert',true);
  expect(screen.getByRole('button',{name:'Stage all'})).toBeDisabled();
  expect(screen.getByRole('button',{name:'Discard all unstaged changes'})).toBeDisabled();
  expect(screen.getByLabelText('Commit subject')).toBeDisabled();
  await fireEvent.click(screen.getByRole('button',{name:'Cancel'}));
  expect(api.CancelAICommit).toHaveBeenCalledWith('job-1');expect(git.busy).toBe('ai-commit');
  api.AICommitStatus.mockResolvedValue({...planning,phase:'cancelled',done:true,completed:1,total:2,stopping:true});
  await waitFor(()=>expect(git.busy).toBe(''));
  expect(git.notice).toContain('Cancelled after 1 commit');expect(api.Commit).not.toHaveBeenCalled();
 });
 it('keeps the section locked after a transient progress failure',async()=>{
  const {git}=setup();api.StartAICommit.mockResolvedValue(planning);
  api.AICommitStatus.mockRejectedValueOnce(new Error('Disconnected')).mockResolvedValue({...planning,phase:'cancelled',done:true});
  const done=git.commitWithAI('pinned',true);
  await waitFor(()=>expect(git.error).toContain('Disconnected'));
  expect(git.busy).toBe('ai-commit');await git.cancelAICommit();expect(api.CancelAICommit).toHaveBeenCalledWith('job-1');
  await done;expect(git.busy).toBe('');
 });
 it('joins selected and all actions without repeating Stage',async()=>{
  const {onact}=setup();await fireEvent.click(screen.getByRole('button',{name:'Inspect unstaged src/new.ts'}));
  const all=screen.getByRole('button',{name:'Stage all'});expect(all).toHaveTextContent(/^All$/);
  expect(all.closest('.stage-group-actions')).toHaveClass('joined');
  expect(screen.getByRole('button',{name:'Stage 1 selected files'})).toHaveTextContent('Stage 1');
  await fireEvent.click(all);expect(onact).toHaveBeenCalledWith('stage',['src/new.ts']);
 });
});
