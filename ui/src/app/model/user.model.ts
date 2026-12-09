import { AuthConsumer, AuthDriverManifest, AuthSession } from './authentication.model';

export class PermissionSummaryProject {
    roles: string[];
    workflows: { [name: string]: string[] };
    variable_sets: { [name: string]: string[] };
}

export class PermissionSummary {
    global: string[];
    regions: { [region: string]: string[] };
    projects: { [key: string]: PermissionSummaryProject };
}

export const UserRings = ['USER', 'MAINTAINER', 'ADMIN'];

export class AuthSummary {
    user: AuthentifiedUser;
    consumer: AuthConsumer;
    session: AuthSession;
    driverManifest: AuthDriverManifest;
    // Ring the session runs with, at most the user's ring.
    ring: string;
    // MFA is validated for the session in this browser.
    mfa: boolean;

    constructor() { }

    isAdmin(): boolean {
        return this.ring === 'ADMIN';
    }

    isMaintainer(): boolean {
        return this.ring === 'MAINTAINER' || this.ring === 'ADMIN';
    }

    // Rings the session can be set to, builtin consumers act with their user's ring.
    availableRings(): Array<string> {
        if (this.consumer.type === 'builtin') {
            return [];
        }
        return UserRings.slice(0, UserRings.indexOf(this.user.ring) + 1);
    }

    // MFA can be validated for the session, builtin consumers have none.
    supportsMFA(): boolean {
        return this.driverManifest.support_mfa && this.consumer.type !== 'builtin';
    }

    ringNeedsSignin(ring: string): boolean {
        return ring === 'ADMIN' && this.driverManifest.support_mfa;
    }
}

export class AuthentifiedUser {
    id: string;
    created: string;
    username: string;
    fullname: string;
    ring: string;
    organization: string;
    disabled: boolean;
}

export class UserLink {
    username: string;
    type: string;
}

export class User {
    id: number;
    username: string;
    fullname: string;
    email: string;
    admin: boolean;
    token: string;
    password: string;
}

export class UserLoginRequest {
    username: string;
    password: string;
    request_token: string;
}

export class UserContact {
    id: number;
    created: string;
    user_id: string;
    type: string;
    value: string;
    primary: boolean;
    verified: boolean;
}

export class Schema {
    application: string;
    pipeline: string;
    environment: string;
    workflow: string;
}

export class UserGPGKey {
    id: string;
    authentified_user_id: string;
    key_id: string;
    public_key: string;
    created: string;
}