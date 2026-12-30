package user

type createUserRequest struct {
	Username string `json:"username"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

type createUserResponse struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Email    string `json:"email"`
}

type getUserResponse struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
}

type loginUserRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// meResponse is the authenticated user's own profile + settings (GET/PUT
// /api/v1/me). timezone is IANA. max_open is how many requests one person may
// have waiting for the user at once, and how many let through and not finished:
// their own number, or the server's.
type meResponse struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Timezone string `json:"timezone"`
	MaxOpen  int    `json:"max_open"`
}

// updateMeRequest uses pointers so an omitted field is distinguishable from an
// explicit empty string (only present fields overwrite the stored value).
// username/email are immutable in v1 — deliberately not here.
type updateMeRequest struct {
	Name     *string `json:"name"`
	Timezone *string `json:"timezone"`
	MaxOpen  *int    `json:"max_open"`
}

// Session is the signed-in payload POST /api/v1/login returns. It is exported
// because every sign-in path must answer with the SAME shape (the password
// login, Google sign in, the device sign in), so the frontend has one
// success branch.
type Session struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Token    string `json:"token"` // JWT — send as `Authorization: Bearer <token>` on protected calls
}

// loginUserResponse is the historical name of the login payload, kept as an
// alias so the handler reads unchanged.
type loginUserResponse = Session
