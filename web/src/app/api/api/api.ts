export * from './auth.service';
import { AuthService } from './auth.service';
export * from './pets.service';
import { PetsService } from './pets.service';
export * from './system.service';
import { SystemService } from './system.service';
export const APIS = [AuthService, PetsService, SystemService];
