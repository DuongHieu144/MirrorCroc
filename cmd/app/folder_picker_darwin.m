//go:build darwin && !ios && cgo && !ci

#import <AppKit/AppKit.h>
#include <stdint.h>

extern void mirrorcrocFolderChosen(uintptr_t callback, char *path, char *message);

void mirrorcrocChooseFolder(uintptr_t window, uintptr_t callback) {
    // Never wait for filesystem permission or run a modal loop on Fyne's UI goroutine.
    dispatch_async(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            @try {
                NSOpenPanel *panel = [NSOpenPanel openPanel];
                panel.title = @"Chọn thư mục";
                panel.prompt = @"Chọn";
                panel.canChooseFiles = NO;
                panel.canChooseDirectories = YES;
                panel.allowsMultipleSelection = NO;
                panel.canCreateDirectories = YES;
                [panel beginSheetModalForWindow:(NSWindow *)window
                    completionHandler:^(NSModalResponse response) {
                        char *path = NULL;
                        if (response == NSModalResponseOK) {
                            path = (char *)panel.URL.fileSystemRepresentation;
                        }
                        mirrorcrocFolderChosen(callback, path, NULL);
                    }];
            } @catch (NSException *exception) {
                mirrorcrocFolderChosen(callback, NULL, (char *)exception.reason.UTF8String);
            }
        }
    });
}
