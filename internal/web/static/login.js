// Login page: log in, or create an account and log in.
import { $, api, onSubmit } from './common.js';

const credentials = (fields) => ({ username: fields.username.value, password: fields.password.value });

// login logs in for TOKEN_EXPIRE, or for 30 days if the box is checked. The form of a new account has no box.
async function login(fields) {
	await api('POST', '/login' + (fields.stay?.checked ? '?expire=720h' : ''), credentials(fields));
	location.assign('/app/');
}

export function init() {
	onSubmit($('#login-form'), login);
	const register = $('#register-form');
	if (register) {
		onSubmit(register, async (fields) => {
			await api('POST', '/register', credentials(fields));
			await login(fields);
		});
	}
}
