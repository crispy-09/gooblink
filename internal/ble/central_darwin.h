#define GL_SERVICE "FA0672B9-CF33-4A0F-A42C-19BE6FF008DA"
#define GL_RX "FA0672B9-CF33-4A0F-A42C-19BE6FF008DB"
#define GL_TX "FA0672B9-CF33-4A0F-A42C-19BE6FF008DC"

void gl_init(void);
void gl_renew(void);
void gl_connect(void);
void gl_cancel(void);
void gl_write(const void *data, int len);
void gl_read_rssi(void);
void gl_open_channel(int psm);
void gl_scan_all(int on);
void gl_prefer(const char *ident);
