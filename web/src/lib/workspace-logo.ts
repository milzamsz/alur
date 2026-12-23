// The colors a workspace can wear, with the classes that paint them. Static strings, so Tailwind sees every one.
export const logoColors = ['teal', 'blue', 'violet', 'rose', 'amber', 'slate'] as const;
export type LogoColor = (typeof logoColors)[number];

export const logoPaint: Record<LogoColor, string> = {
	teal: 'bg-teal-600 text-white',
	blue: 'bg-blue-600 text-white',
	violet: 'bg-violet-600 text-white',
	rose: 'bg-rose-600 text-white',
	amber: 'bg-amber-500 text-black',
	slate: 'bg-slate-600 text-white'
};

// The classes for a workspace's mark: its color, or the app's own when it chose none.
export const markClass = (color: string) => (color in logoPaint ? logoPaint[color as LogoColor] : 'bg-primary text-primary-foreground');
