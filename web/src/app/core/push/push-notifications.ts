import { Injectable, effect, inject } from '@angular/core';
import { Router } from '@angular/router';
import { Capacitor } from '@capacitor/core';
import { PushNotifications } from '@capacitor/push-notifications';
import { firstValueFrom } from 'rxjs';
import { PushService } from '../../api/api/push.service';
import { PushDevice } from '../../api/model/push-device';
import { PushDeviceRegisterPlatformEnum } from '../../api/model/push-device-register';
import { Session } from '../auth/session';

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/** The in-app route a tapped reminder push opens, or null when the payload names no valid pet. */
export function pushToRoute(data: Record<string, unknown> | undefined): string | null {
  const petId = data?.['petId'];
  return typeof petId === 'string' && UUID.test(petId) ? `/pets/${petId}` : null;
}

/**
 * Native only (ADR-007): asks for notification permission once the user is signed in, registers the
 * FCM/APNs token with the API (BR-104) and opens the pet when a reminder push is tapped.
 * The web path does nothing. Tokens and message text are never logged (BR-31).
 */
@Injectable({ providedIn: 'root' })
export class PushRegistration {
  private readonly api = inject(PushService);
  private readonly session = inject(Session);
  private readonly router = inject(Router);
  private deviceId: string | null = null;
  private listening = false;

  init(): void {
    if (!Capacitor.isNativePlatform()) {
      return;
    }
    void this.listen();
    effect(() => {
      if (this.session.isAuthenticated()) {
        void this.enable();
      }
    });
  }

  /** Asks for permission (the OS prompt) and starts registration. Denied permission is not an error. */
  async enable(): Promise<void> {
    try {
      let status = await PushNotifications.checkPermissions();
      if (status.receive === 'prompt' || status.receive === 'prompt-with-rationale') {
        status = await PushNotifications.requestPermissions();
      }
      if (status.receive === 'granted') {
        await PushNotifications.register();
      }
    } catch {
      // Push is best effort; the app works without it.
    }
  }

  /** Removes this device from the caller's devices (call while still signed in, e.g. before logout). */
  async unregister(): Promise<void> {
    const id = this.deviceId;
    this.deviceId = null;
    if (!id) {
      return;
    }
    try {
      await firstValueFrom(this.api.unregisterPushDevice({ deviceId: id }));
    } catch {
      // A 404 or network failure must not block logout.
    }
  }

  /** Sends the token to the API. Repeating it is safe: the same device id comes back. */
  async registerToken(token: string): Promise<void> {
    if (!this.session.isAuthenticated()) {
      return;
    }
    const platform =
      Capacitor.getPlatform() === 'ios'
        ? PushDeviceRegisterPlatformEnum.Ios
        : PushDeviceRegisterPlatformEnum.Android;
    try {
      const device: PushDevice = await firstValueFrom(
        this.api.registerPushDevice({ pushDeviceRegister: { platform, token } }),
      );
      this.deviceId = device.id;
    } catch {
      // Retried at the next launch or sign-in.
    }
  }

  /** Opens the pet named by a tapped push. The auth guard handles a signed-out user (BR-49). */
  open(data: Record<string, unknown> | undefined): void {
    const route = pushToRoute(data);
    if (route) {
      void this.router.navigateByUrl(route);
    }
  }

  private async listen(): Promise<void> {
    if (this.listening) {
      return;
    }
    this.listening = true;
    await PushNotifications.addListener('registration', ({ value }) => void this.registerToken(value));
    await PushNotifications.addListener('registrationError', () => undefined);
    await PushNotifications.addListener('pushNotificationActionPerformed', (action) =>
      this.open(action.notification.data as Record<string, unknown> | undefined),
    );
  }
}
