// "Send to Phone" in the Services menu (and the Share-like right-click › Services in Finder and every text field):
// the provider object NSApp calls for the NSServices entry in Info.plist (NSMessage sendToPhone).

#import <AppKit/AppKit.h>
#include "services_darwin.h"

extern void goServiceFiles(char *paths);   // newline-separated
extern void goServiceText(char *text);

@interface GLServices : NSObject
@end

@implementation GLServices
- (void)sendToPhone:(NSPasteboard *)pb userData:(NSString *)userData error:(NSString **)error {
    @autoreleasepool {
        NSArray<NSURL *> *urls = [pb readObjectsForClasses:@[NSURL.class] options:@{NSPasteboardURLReadingFileURLsOnlyKey: @YES}];
        if (urls.count > 0) {
            NSMutableArray *paths = [NSMutableArray array];
            for (NSURL *u in urls) if (u.isFileURL && u.path) [paths addObject:u.path];
            goServiceFiles((char *)[paths componentsJoinedByString:@"\n"].UTF8String);
            return;
        }
        NSString *s = [pb stringForType:NSPasteboardTypeString];
        if (!s) {
            NSArray<NSURL *> *any = [pb readObjectsForClasses:@[NSURL.class] options:nil];
            s = any.firstObject.absoluteString;
        }
        if (s.length) { goServiceText((char *)s.UTF8String); return; }
        if (error) *error = @"Nothing to send to the phone";
    }
}
@end

static GLServices *provider;

void pf_services_register(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (!provider) provider = [GLServices new];
        NSApp.servicesProvider = provider;
        NSUpdateDynamicServices();
    });
}

// For tests: calls the provider as the Services menu would, with a private pasteboard holding these files (paths
// separated by newlines) or this text. Returns the error the provider set, or NULL.
char *pf_services_try(const char *paths, const char *text) {
    @autoreleasepool {
        GLServices *p = [GLServices new];
        NSPasteboard *pb = [NSPasteboard pasteboardWithUniqueName];
        [pb clearContents];
        if (paths && paths[0]) {
            NSMutableArray *urls = [NSMutableArray array];
            for (NSString *s in [[NSString stringWithUTF8String:paths] componentsSeparatedByString:@"\n"])
                [urls addObject:[NSURL fileURLWithPath:s]];
            [pb writeObjects:urls];
        } else if (text && text[0]) {
            [pb setString:[NSString stringWithUTF8String:text] forType:NSPasteboardTypeString];
        }
        NSString *err = nil;
        [p sendToPhone:pb userData:@"" error:&err];
        [pb releaseGlobally];
        return err ? strdup(err.UTF8String) : NULL;
    }
}
