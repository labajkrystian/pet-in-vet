import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { of } from 'rxjs';
import { PushService } from '../../api/api/push.service';
import { Session } from '../auth/session';
import { PushRegistration, pushToRoute } from './push-notifications';

const PET = '0b6f3c1e-7a44-4c52-9a55-2f1d6f7f3a10';

describe('pushToRoute', () => {
  it('opens the pet named in the payload', () => {
    expect(pushToRoute({ petId: PET })).toBe(`/pets/${PET}`);
  });

  it('ignores payloads without a valid pet id', () => {
    expect(pushToRoute(undefined)).toBeNull();
    expect(pushToRoute({})).toBeNull();
    expect(pushToRoute({ petId: '../../account' })).toBeNull();
    expect(pushToRoute({ petId: 42 })).toBeNull();
  });
});

describe('PushRegistration', () => {
  function setup(signedIn: boolean) {
    const navigateByUrl = vi.fn().mockResolvedValue(true);
    const registerPushDevice = vi.fn().mockReturnValue(of({ id: 'dev-1', platform: 'android', createdAt: '' }));
    const unregisterPushDevice = vi.fn().mockReturnValue(of(undefined));
    TestBed.configureTestingModule({
      providers: [
        { provide: Router, useValue: { navigateByUrl } },
        { provide: PushService, useValue: { registerPushDevice, unregisterPushDevice } },
        { provide: Session, useValue: { isAuthenticated: () => signedIn } },
      ],
    });
    return { push: TestBed.inject(PushRegistration), navigateByUrl, registerPushDevice, unregisterPushDevice };
  }

  it('navigates to the pet when a reminder push is tapped', () => {
    const { push, navigateByUrl } = setup(true);
    push.open({ petId: PET });
    push.open({ petId: 'nope' });
    expect(navigateByUrl).toHaveBeenCalledTimes(1);
    expect(navigateByUrl).toHaveBeenCalledWith(`/pets/${PET}`);
  });

  it('registers the device token with the API and unregisters it on logout', async () => {
    const { push, registerPushDevice, unregisterPushDevice } = setup(true);
    await push.registerToken('fcm-token');
    expect(registerPushDevice).toHaveBeenCalledWith({
      pushDeviceRegister: { platform: 'android', token: 'fcm-token' },
    });
    await push.unregister();
    expect(unregisterPushDevice).toHaveBeenCalledWith({ deviceId: 'dev-1' });
    await push.unregister();
    expect(unregisterPushDevice).toHaveBeenCalledTimes(1);
  });

  it('does not register while signed out', async () => {
    const { push, registerPushDevice } = setup(false);
    await push.registerToken('fcm-token');
    expect(registerPushDevice).not.toHaveBeenCalled();
  });

  it('does nothing on the web', () => {
    const { push } = setup(true);
    expect(() => push.init()).not.toThrow();
  });
});
