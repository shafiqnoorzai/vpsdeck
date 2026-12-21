package store

// User is a panel administrator.
type User struct {
	ID           int64  `json:"id"`
	Username     string `json:"username"`
	Email        string `json:"email"`
	Name         string `json:"name"`
	PasswordHash string `json:"-"`
	Role         string `json:"role"`
	CreatedAt    int64  `json:"created_at"`
	LastLoginAt  int64  `json:"last_login_at"`
}

// Session is an authenticated browser session. Only the token hash is stored.
type Session struct {
	TokenHash string
	UserID    int64
	CSRFToken string
	IP        string
	UserAgent string
	CreatedAt int64
	ExpiresAt int64
	User      User
}

// Activity is one entry in the audit log.
type Activity struct {
	ID        int64  `json:"id"`
	UserID    int64  `json:"user_id"`
	Username  string `json:"username"`
	Action    string `json:"action"`
	Target    string `json:"target"`
	Status    string `json:"status"`
	Detail    string `json:"detail"`
	IP        string `json:"ip"`
	CreatedAt int64  `json:"created_at"`
}

// Domain is a domain name tracked by the panel.
type Domain struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Registrar   string `json:"registrar"`
	ExpiresAt   string `json:"expires_at"`
	Nameservers string `json:"nameservers"`
	Notes       string `json:"notes"`
	RecordCount int    `json:"record_count"`
	SiteCount   int    `json:"site_count"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

// DNSRecord is a record inside a managed zone.
type DNSRecord struct {
	ID        int64  `json:"id"`
	DomainID  int64  `json:"domain_id"`
	Domain    string `json:"domain,omitempty"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	Content   string `json:"content"`
	TTL       int    `json:"ttl"`
	Priority  int    `json:"priority"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

// Site is a website served by Caddy.
type Site struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Domain     string `json:"domain"`
	Aliases    string `json:"aliases"`
	Type       string `json:"type"` // static, php, proxy
	RootPath   string `json:"root_path"`
	Upstream   string `json:"upstream"`
	PHPVersion string `json:"php_version"`
	TLSMode    string `json:"tls_mode"` // auto, internal, custom, off
	CertFile   string `json:"cert_file"`
	KeyFile    string `json:"key_file"`
	Status     string `json:"status"` // active, disabled
	CreatedAt  int64  `json:"created_at"`
	UpdatedAt  int64  `json:"updated_at"`
}

// MailDomain is a domain handled by the bundled Docker Mailserver stack.
type MailDomain struct {
	Domain        string `json:"domain"`
	DKIMSelector  string `json:"dkim_selector"`
	DKIMPublicKey string `json:"dkim_public_key"`
	DKIMCreatedAt int64  `json:"dkim_created_at"`
	CreatedAt     int64  `json:"created_at"`
	MailboxCount  int    `json:"mailbox_count"`
	AliasCount    int    `json:"alias_count"`
}

// Mailbox mirrors an account provisioned in Docker Mailserver.
type Mailbox struct {
	ID          int64  `json:"id"`
	Email       string `json:"email"`
	Domain      string `json:"domain"`
	LocalPart   string `json:"local_part"`
	DisplayName string `json:"display_name"`
	QuotaMB     int    `json:"quota_mb"`
	CreatedAt   int64  `json:"created_at"`
}

// MailAlias is a forwarding address.
type MailAlias struct {
	ID          int64  `json:"id"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
	Domain      string `json:"domain"`
	CreatedAt   int64  `json:"created_at"`
}

// Backup records one archive or database dump on local disk.
type Backup struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"` // panel, site, database
	Target    string `json:"target"`
	Filename  string `json:"filename"`
	Size      int64  `json:"size"`
	Status    string `json:"status"`
	CreatedAt int64  `json:"created_at"`
}
