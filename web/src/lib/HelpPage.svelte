<script lang="ts">
	// The help page: how to work with Gordon from the web app, in one
	// place (it replaces the cheatsheet that used to live on a task). Static text: the keys come from shortcuts.ts and keynav.ts,
	// which the app binds, so this list cannot drift from them.
	import { FIRST_KEY, LAST_KEY, NEXT_KEYS, PREV_KEYS } from './keynav';
	import { GLOBAL_SHORTCUTS } from './shortcuts';

	/** The page's sections, in order: the contents link to each by id. */
	const SECTIONS = [
		{ id: 'tasks', title: 'Tasks and their status' },
		{ id: 'start', title: 'Starting, stopping and closing' },
		{ id: 'messages', title: 'Talking to the agent' },
		{ id: 'quick-add', title: 'Quick add' },
		{ id: 'plan-now', title: 'Planning first' },
		{ id: 'pull-requests', title: 'Pull requests' },
		{ id: 'subtasks', title: 'Subtasks and chains' },
		{ id: 'keys', title: 'Keyboard' }
	] as const;
</script>

<section class="surface help">
	<nav aria-label="Help contents">
		<ul>
			{#each SECTIONS as s (s.id)}
				<li><a href={`#${s.id}`}>{s.title}</a></li>
			{/each}
		</ul>
	</nav>

	<h2 id="tasks">{SECTIONS[0].title}</h2>
	<p>
		Every task belongs to one project and has one agent (the project's default unless you pick another), a mode and
		a status. Gordon moves the status itself:
	</p>
	<dl>
		<dt>backlog</dt>
		<dd>Not started, or stopped by Cancel.</dd>
		<dt>queued</dt>
		<dd>A start waits for the tasks blocking it to be done, or for a run limit; it starts by itself.</dd>
		<dt>running</dt>
		<dd>An agent run of the task is under way or about to start.</dd>
		<dt>waiting on you</dt>
		<dd>
			A run ended with no pull request open: read its reply in the thread. Also after a pull request closed unmerged,
			or while post-merge steps or subtask proposals wait for your go. These tasks fill the inbox.
		</dd>
		<dt>review</dt>
		<dd>The agent's pull request is open; its reviews and checks are running.</dd>
		<dt>ready to merge</dt>
		<dd>Its checks and reviews passed and no agent is working on it.</dd>
		<dt>done</dt>
		<dd>The pull request merged (and its post-merge steps ran), or you closed it as done.</dd>
		<dt>won't do</dt>
		<dd>Closed without being done.</dd>
	</dl>
	<p>
		The mode says what a start does: <strong>do</strong> works on a branch and opens a pull request,
		<strong>chat</strong> (in a project with a chat lane) has the project's warm session answer the description in
		seconds, changing nothing.
	</p>

	<h2 id="start">{SECTIONS[1].title}</h2>
	<p>
		The board shows six active lanes (backlog, queued, running, waiting on you, review, ready to merge), after three
		lanes of their own: <em>needs approval</em>;
		<em>planning</em>, the backlog and waiting tasks whose plan the project Session is drafting or is about to,
		back in their lane once it answers; and <em>starts after blockers</em>, the queued tasks another open task
		blocks or that are snoozed until unblocked: each starts by itself once its blockers are done, its card naming
		the one it waits for, with <strong>Don't start</strong> to cancel the queued start. A backlog or waiting task
		another open task blocks stays in its own lane, its card saying what blocks it: nothing starts it but you. Done
		and won't do are a counted view above them, a button naming how many it holds, not lanes of their own. Clicking a card, or its own <strong>Task controls</strong> button, opens a task drawer with the same
		controls as the task page: its resolved agent, effort and resources, Cancel when it applies, and both close
		buttons.
	</p>
	<ul>
		<li>
			<strong>Dispatch</strong>: the drawer's Dispatch button, or a saved idea's Dispatch button on its card
			(sends at once: there is no plan to miss); on the task page, the stage stepper's <strong>Skip to Run ▸</strong>,
			which shows the run settings (kind, agent, effort, cores, memory, account, Local, Auto merge) to confirm with
			<strong>Start</strong>. Dragging a card into the
			<em>running</em> lane opens its drawer on its resolved settings instead of starting it at once, so a plan
			ready for review is never approved sight unseen by a drag. In the new-task form, <strong>Start at</strong>
			picks where the task starts: <strong>Draft</strong> (saved to the backlog, nothing starts),
			<strong>Plan</strong> (the project's session drafts a plan you approve; disabled, with its reason, for an ops task
			or a project without an ask session) or <strong>Run</strong> (the agent starts now). The button reads
			<strong>Create</strong>, <strong>Create &amp; plan</strong> or <strong>Create &amp; run</strong>, and
			<kbd>Ctrl</kbd>+<kbd>Enter</kbd> presses it; <kbd>Enter</kbd> only adds a line to the idea field. Its
			<strong>Run settings</strong> line (kind, agent, effort, cores, memory, account), used by Run or as the plan's
			defaults, opens the run settings with <strong>Change</strong>; Local and Auto merge are toggles beside it. The
			form makes a code task, or an ops task once its kind is ops; a chat task comes from the quick-add line's
			<code>*chat</code>.
		</li>
		<li>
			<strong>Plan</strong>: a saved idea (a do task in the backlog, not archived, deleted or awaiting approval,
			never planned or with its last planning request cancelled, no plan approved and no run recorded) offers it
			beside Dispatch on its board card and as <strong>Plan this task</strong> in its task page's stage stepper
			(disabled there, with its reason, for an ops task or a project without an ask session), when its project has an
			ask session; it asks that session for a plan without starting anything. Plan goes once a plan is requested or a start is;
			while the request is under way the board card offers neither, but the task page keeps Skip to Run until a start is
			requested, its plan answered or not (a start then supersedes the request).
		</li>
		<li>
			<strong>Keep for later</strong>: a plan ready for review waits on you until you approve it, ask for changes,
			or keep it for later, which sends the task back to the backlog, out of <em>waiting on you</em>, its card
			marked <em>Plan kept</em>; the kept plan can still be approved on its task page
			whenever you are ready. When a planning request fails, Keep for later ends it and leaves the task in the
			backlog as a saved idea, to plan or start later.
		</li>
		<li>
			<strong>Cancel</strong> (<strong>Stop run</strong> on the stepper) stops a running or queued agent; its work so far
			stays on the branch. In review it stops the pull request's live follow-up, review or conflict run, and the task stays
			in review.
		</li>
		<li>
			<strong>Approve</strong>: a subtask an agent proposes waits in the board's <em>needs approval</em> lane
			(its proposed siblings grouped under their parent plan) and the inbox's <em>waiting for approval</em>
			section, and never starts, until it is approved or rejected on its page or its parent's. A task whose plan
			waits for your approval (never started, its Session not revising it) is listed there too, marked
			<em>plan</em>, until its plan is approved or the task closed.
		</li>
		<li>
			<strong>Close as done</strong> or <strong>Close as won't do</strong> closes the task and cancels its runs,
			from the task page or a card's drawer. Dragging a card onto the <em>Closed</em> view's button opens its
			drawer on that explicit choice, rather than closing it at once.
		</li>
		<li><strong>Delete</strong> is for a task filed by mistake: it is closed and left off the board, the list and the inbox.</li>
		<li>
			The agent, cores and memory are changed on the task page; a run under way keeps what it started with. The
			project's defaults (agent, mode, effort, reviewers, concurrency) are on its Settings page, picked with its
			Project menu; the defaults of every project (auto merge, cores, memory) are under its
			<a href="/settings#global">Global settings</a>.
		</li>
	</ul>
	<p>A refused command shows in the thread with its reason.</p>

	<h2 id="messages">{SECTIONS[2].title}</h2>
	<p>The reply box at the bottom of a task's thread sends a message with the button you press:</p>
	<dl>
		<dt>Note</dt>
		<dd>Recorded in the thread; it starts nothing, and agents read it as yours.</dd>
		<dt>Chat</dt>
		<dd>The project's chat lane answers in seconds and changes nothing (only in a project with one).</dd>
		<dt>Revise</dt>
		<dd>
			Shown while a plan is proposed: the project Session drafts the plan's next revision from your text.
		</dd>
		<dt>Send to agent</dt>
		<dd>
			Shown on a started task: its agent runs on the message after the run answering the task, continuing the work
			(amending the open pull request). A task not started takes none: the stage's actions start it.
		</dd>
	</dl>
	<p>
		<kbd>Ctrl</kbd>+<kbd>Enter</kbd> sends with Chat (the filled button), or, in a project without a chat lane, with Revise
		or Send to agent when the box shows one. <kbd>Ctrl</kbd>+<kbd>Shift</kbd>+<kbd>Enter</kbd> sends with Revise or Send
		to agent; <kbd>Shift</kbd>+<kbd>Enter</kbd> alone is a new line. Paste, drop or attach files to attach them to the task.
	</p>
	<p>
		A message still waiting for its run can be taken back. Typing <code>#</code> at the start of a word opens the
		relation picker. On GitHub, your comment or review on an agent's pull request goes to that task's agent;
		starting it with <code>/gordon</code> always makes it a request.
	</p>
	<p>
		<strong>Chat</strong> (<kbd>c</kbd>) is the global chat: one thread, no project's, whose chat reads every
		project's tasks and changes nothing. When Settings chooses the global Session's model, the chat's header names it.
		A project with a chat Session has its own chat too, answered by that Session: <kbd>c</kbd> on one of the project's
		pages, or its <strong>Project chat</strong> link, opens it, and every chat page lists the others.
	</p>

	<h2 id="quick-add">{SECTIONS[3].title}</h2>
	<p>
		<kbd>n</kbd> opens a one-line form: the line is the title, and a word starting with a sigil sets a field.
		<kbd>Tab</kbd> carries the line into the full form.
	</p>
	<table>
		<thead><tr><th scope="col">Token</th><th scope="col">Sets</th></tr></thead>
		<tbody>
			<tr><td><code>+gordon</code></td><td>the project</td></tr>
			<tr><td><code>@claude-opus</code></td><td>the agent</td></tr>
			<tr><td><code>*do</code> <code>*chat</code></td><td>the mode (<code>*ask</code> still works: it is the chat mode's stored name)</td></tr>
			<tr>
				<td><code>*local</code> <code>*manual-steps</code> <code>*auto-merge</code> <code>*no-auto-merge</code></td>
				<td>a flag</td>
			</tr>
			<tr><td><code>!high</code></td><td>the effort (one the agent takes)</td></tr>
			<tr><td><code>cores:name</code> <code>mem:name</code></td><td>a configured cores or memory choice</td></tr>
			<tr>
				<td><code>#12</code> <code>#parent:12</code> <code>#blocked:12</code> <code>#related:12</code></td>
				<td>a relation to task 12</td>
			</tr>
		</tbody>
	</table>
	<p>
		Write <code>\@word</code> or <code>"@word"</code> to keep it as text. An unknown value shows as an error chip and is
		never dropped.
	</p>

	<h2 id="plan-now">{SECTIONS[4].title}</h2>
	<p>
		Not sure what a task takes yet? Write it as free text ("let's translate gordon to italian") and press
		<kbd>Ctrl</kbd>+<kbd>Enter</kbd> on the quick-add line, or create it at <strong>Plan</strong> in the new-task form
		(only in a project with a chat lane). Gordon saves a do task in the backlog, the text as its description (its first line the
		title when you gave none), and asks the project's session for a plan: nothing starts. On the quick-add line,
		<kbd>Enter</kbd> saves the task for later instead and <kbd>Shift</kbd>+<kbd>Enter</kbd> dispatches it.
	</p>

	<p>
		Then, from the task page's stage stepper, approve the plan (<strong>Approve &amp; run</strong>, or
		<strong>Approve &amp; queue subtasks</strong> for a plan split into subtasks) or keep it for later
		(<strong>Keep for later</strong>); to ask for changes, write them in the composer and send them with
		<strong>Revise</strong>. Once you request changes, these actions hide until the revised plan is ready, and come back if the request is refused, fails or is cancelled.
	</p>

	<h2 id="pull-requests">{SECTIONS[5].title}</h2>
	<ul>
		<li>
			Every push to an agent's pull request is reviewed. A blocking review, or suggestions when the task fixes
			suggestions (a project setting, on by default), starts a follow-up run that fixes them, up to a round limit.
			<strong>Re-review</strong> reviews the current head again.
		</li>
		<li>
			Once checks and reviews pass, the task becomes <em>ready to merge</em>. A round limit reached with findings left
			says so in the thread instead.
		</li>
		<li>
			<strong>Auto merge</strong> (or <code>*auto-merge</code>) merges the pull request as soon as it is ready; a
			merge GitHub refuses is reported in the thread. While it is on, the button shows <em>Auto merge on</em>; click
			it again to turn auto merge off.
		</li>
		<li>
			<strong>Merge</strong> merges the pull request now, once Gordon found its head ready to merge; it asks first, and
			is not offered while auto merge is on. A merge GitHub refuses (branch protection, a conflict) is reported in the
			thread.
		</li>
		<li>
			<strong>Post-merge steps</strong>: when an agent declared recipes to run after the merge, the merged task waits
			on you with their list; the <code>run-steps</code> command runs them in order, stopping at the first failure.
			The web app has no button for it yet: send it through <code>POST /v2/tasks/&#123;id&#125;/commands</code>.
		</li>
		<li>
			A task flagged <strong>manual steps after merge</strong> has commands for you to run by hand once merged (the
			agent lists them in the thread). <strong>local</strong> means what is left needs an agent on your laptop.
		</li>
	</ul>

	<h2 id="subtasks">{SECTIONS[6].title}</h2>
	<ul>
		<li>
			An agent may split its task into subtasks. Every subtask is a proposal the owner approves: it waits on the
			parent's Subtasks page for <strong>Approve subtask</strong> or Reject. <strong>Approve all and start</strong>
			approves the ones waiting and starts the parent's chain in one go, so they run in their blocked-by order. It is
			not offered while the task's own plan waits for its decision: the stage stepper's <strong>Approve</strong> approves
			the plan, and no subtask button does.
		</li>
		<li>
			A task a chat message files, in any project, goes straight to its project's backlog, related to the chatted task,
			with no go to wait for; nothing starts it but you. One a chat message filed earlier as a proposal of the chatted
			task still waits for your go (<strong>Approve task</strong>); approved, it waits in its backlog until you start it.
		</li>
		<li>
			A task waits for every task blocking it. On a blocked task, Dispatch reads <strong>Start when unblocked</strong>:
			it queues the task, which starts by itself once they are done. A blocked task you never started stays where it
			is when its last blocker is done, and Gordon posts a notice inviting you to start it.
		</li>
		<li>
			Starting a chain parent runs its subtasks, one at a time unless the project runs them in parallel; Cancel on
			the parent pauses it. The Subtasks page shows the schedule.
		</li>
	</ul>

	<h2 id="keys">{SECTIONS[7].title}</h2>
	<p>Outside a text field, without Ctrl, Cmd or Alt:</p>
	<table>
		<thead><tr><th scope="col">Key</th><th scope="col">Does</th></tr></thead>
		<tbody>
			{#each GLOBAL_SHORTCUTS as s (s.keys)}
				<tr><td><kbd>{s.keys}</kbd></td><td>{s.does}</td></tr>
			{/each}
			<tr>
				<td><kbd>{NEXT_KEYS.join(' / ')}</kbd> <kbd>{PREV_KEYS.join(' / ')}</kbd> <kbd>{FIRST_KEY}</kbd> <kbd>{LAST_KEY}</kbd></td>
				<td>Move along the rows of the inbox and the list; <kbd>Enter</kbd> opens one</td>
			</tr>
			<tr><td><kbd>Ctrl</kbd>/<kbd>Cmd</kbd>+<kbd>Enter</kbd></td><td>Send a reply, a chat message or a description</td></tr>
			<tr><td><kbd>Ctrl</kbd>/<kbd>Cmd</kbd>+<kbd>Shift</kbd>+<kbd>Enter</kbd></td><td>Send the reply box's Revise or Send to agent</td></tr>
			<tr><td><kbd>Escape</kbd></td><td>Close a dialog</td></tr>
		</tbody>
	</table>
</section>

<style>
	.help nav ul {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-3);
		list-style: none;
		margin: 0 0 var(--space-4);
		padding: 0;
	}
	.help h2 {
		margin-top: var(--space-4);
	}
	dt {
		font-weight: 600;
	}
	dd {
		margin: 0 0 var(--space-2) var(--space-4);
	}
	table {
		border-collapse: collapse;
		margin-bottom: var(--space-3);
	}
	th,
	td {
		text-align: left;
		vertical-align: top;
		padding: var(--space-1) var(--space-3) var(--space-1) 0;
		border-top: 1px solid var(--color-border);
	}
</style>
