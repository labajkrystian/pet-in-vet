import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { DeepLinks, deepLinkToRoute } from './deep-links';

describe('deepLinkToRoute', () => {
  it('maps an invite link to the accept screen route', () => {
    expect(deepLinkToRoute('https://app.petinvet.app/accept-invite?token=abc_-1')).toBe(
      '/accept-invite?token=abc_-1',
    );
    expect(deepLinkToRoute('https://app.petinvet.app/accept-invite/?token=x')).toBe(
      '/accept-invite?token=x',
    );
  });

  it('ignores other paths, custom schemes and garbage', () => {
    expect(deepLinkToRoute('https://app.petinvet.app/pets')).toBeNull();
    expect(deepLinkToRoute('petinvet://accept-invite?token=x')).toBeNull();
    expect(deepLinkToRoute('not a url')).toBeNull();
  });
});

describe('DeepLinks', () => {
  it('navigates to the accept screen when an invite link is opened', () => {
    const navigateByUrl = vi.fn().mockResolvedValue(true);
    TestBed.configureTestingModule({
      providers: [{ provide: Router, useValue: { navigateByUrl } }],
    });
    const links = TestBed.inject(DeepLinks);
    links.open('https://app.petinvet.app/accept-invite?token=t1');
    links.open('https://app.petinvet.app/other');
    expect(navigateByUrl).toHaveBeenCalledTimes(1);
    expect(navigateByUrl).toHaveBeenCalledWith('/accept-invite?token=t1');
  });
});
