import { render, screen } from '@testing-library/angular';
import { Card, EmptyState, Skeleton } from './ui';

describe('shared UI components', () => {
  it('Card projects its content', async () => {
    await render(`<app-card>Hello card</app-card>`, { imports: [Card] });
    expect(screen.getByText('Hello card')).toBeTruthy();
  });

  it('EmptyState shows title, text, decorative image and projected actions', async () => {
    const { container } = await render(
      `<app-empty-state title="Nothing here" text="Add something" image="landing/owner-pets.webp"><button>Add</button></app-empty-state>`,
      { imports: [EmptyState] },
    );
    expect(screen.getByRole('heading', { name: 'Nothing here' })).toBeTruthy();
    expect(screen.getByText('Add something')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Add' })).toBeTruthy();
    const img = container.querySelector('img');
    expect(img?.getAttribute('alt')).toBe('');
  });

  it('EmptyState omits image and text when not given', async () => {
    const { container } = await render(`<app-empty-state title="Empty" />`, {
      imports: [EmptyState],
    });
    expect(container.querySelector('img')).toBeNull();
    expect(container.querySelector('p')).toBeNull();
  });

  it('Skeleton is hidden from assistive tech and sized by inputs', async () => {
    const { container } = await render(`<app-skeleton height="3rem" width="50%" [circle]="true" />`, {
      imports: [Skeleton],
    });
    const el = container.querySelector('app-skeleton') as HTMLElement;
    expect(el.getAttribute('aria-hidden')).toBe('true');
    expect(el.style.height).toBe('3rem');
    expect(el.style.width).toBe('50%');
    expect(el.style.borderRadius).toBe('50%');
  });
});
