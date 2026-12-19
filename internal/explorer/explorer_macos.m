// SPDX-License-Identifier: Unlicense OR MIT

//go:build darwin && !ios
// +build darwin,!ios

#include "_cgo_export.h"
#import <Foundation/Foundation.h>
#import <AppKit/AppKit.h>
#import <UniformTypeIdentifiers/UniformTypeIdentifiers.h>

void exportFile(CFTypeRef viewRef, char * name, int32_t id) {
	NSView *view = (__bridge NSView *)viewRef;

	NSSavePanel *panel = [NSSavePanel savePanel];

    [panel setNameFieldStringValue:@(name)];
	[panel beginSheetModalForWindow:[view window] completionHandler:^(NSInteger result){
		if (result == NSModalResponseOK) {
			exportCallback((char *)[[panel URL].absoluteString UTF8String], id);
		} else {
		    exportCallback((char *)(""), id);
		}
	}];
}

void importFile(CFTypeRef viewRef, char * ext, int32_t id) {
	NSView *view = (__bridge NSView *)viewRef;

	NSOpenPanel *panel = [NSOpenPanel openPanel];

    NSMutableArray<NSString*> *exts = [[@(ext) componentsSeparatedByString:@","] mutableCopy];
    NSMutableArray<UTType*> *contentTypes = [[NSMutableArray alloc]init];

    int i;
    for (i = 0; i < [exts count]; i++) {
        UTType * utt = [UTType typeWithFilenameExtension:exts[i]];
        if (utt != nil){
            [contentTypes addObject:utt];
        }
     }

    [(NSSavePanel*)panel setAllowedContentTypes:[NSArray arrayWithArray:contentTypes]];
	[panel beginSheetModalForWindow:[view window] completionHandler:^(NSInteger result){
		if (result == NSModalResponseOK) {
			importCallback((char *)[[panel URL].absoluteString UTF8String], id);
		} else {
		    importCallback((char *)(""), id);
		}
	}];
}

void importFiles(CFTypeRef viewRef, char * ext, int32_t id) {
	NSView *view = (__bridge NSView *)viewRef;

	NSOpenPanel *panel = [NSOpenPanel openPanel];
	[panel setCanChooseFiles:YES];
	[panel setCanChooseDirectories:NO];
	[panel setAllowsMultipleSelection:YES];

	if (strlen(ext) > 0) {
		NSArray<NSString*> *exts = [@(ext) componentsSeparatedByString:@","];
		NSMutableArray<UTType*> *contentTypes = [[NSMutableArray alloc] init];
		for (NSString *e in exts) {
			UTType *utt = [UTType typeWithFilenameExtension:e];
			if (utt != nil) {
				[contentTypes addObject:utt];
			}
		}
		[(NSSavePanel*)panel setAllowedContentTypes:[NSArray arrayWithArray:contentTypes]];
	}
	[panel beginSheetModalForWindow:[view window] completionHandler:^(NSInteger result){
		if (result == NSModalResponseOK) {
			for (NSURL *url in [panel URLs]) {
				importMultiCallback((char *)[url.absoluteString UTF8String], id, 0);
			}
		}
		importMultiCallback((char *)(""), id, 1);
	}];
}

void chooseFolder(CFTypeRef viewRef, int32_t id) {
	NSView *view = (__bridge NSView *)viewRef;

	NSOpenPanel *panel = [NSOpenPanel openPanel];
	[panel setCanChooseFiles:NO];
	[panel setCanChooseDirectories:YES];
	[panel setAllowsMultipleSelection:NO];
	[panel beginSheetModalForWindow:[view window] completionHandler:^(NSInteger result){
		if (result == NSModalResponseOK) {
			folderCallback((char *)[[panel URL].absoluteString UTF8String], id);
		} else {
			folderCallback((char *)(""), id);
		}
	}];
}
