import { driver } from 'driver.js';
import 'driver.js/dist/driver.css';
import { m } from '#lib/paraglide/messages.js';

// A short walk through the places the checklist points to. It starts only when a person asks for it, and records
// nothing: not that it was taken, not how far. A step whose place is not on the screen (the sidebar of a narrow
// window) is left out rather than shown pointing at nothing.
export function startTour() {
	const steps = [
		{ el: '[data-tour="onboarding"]', title: m.tour_checklist_title(), text: m.tour_checklist_text() },
		{ el: '[data-tour="projects"]', title: m.tour_projects_title(), text: m.tour_projects_text() },
		{ el: '[data-tour="new-work-item"]', title: m.tour_new_title(), text: m.tour_new_text() },
		{ el: '[data-tour="settings"]', title: m.tour_members_title(), text: m.tour_members_text() }
	].filter((s) => {
		const node = document.querySelector<HTMLElement>(s.el);
		return !!node && node.getClientRects().length > 0;
	});
	if (steps.length === 0) return;
	const tour = driver({
		showProgress: true,
		progressText: m.tour_progress({ current: '{{current}}', total: '{{total}}' }),
		nextBtnText: m.tour_next(),
		prevBtnText: m.tour_prev(),
		doneBtnText: m.tour_done(),
		allowKeyboardControl: true,
		steps: steps.map((s) => ({ element: s.el, popover: { title: s.title, description: s.text } }))
	});
	tour.drive();
}
