import * as R from 'resedit'; import fs from 'fs';
const A=new URL('../',import.meta.url).pathname.replace(/^\/([A-Za-z]:)/,'$1'),x=R.NtExecutable.from(fs.readFileSync(A+'Kassett-raw.exe')),r=R.NtExecutableResource.from(x);
const i=R.Data.IconFile.from(fs.readFileSync(A+'kassett.ico'));
R.Resource.IconGroupEntry.replaceIconsForResource(r.entries,1,1033,i.icons.map(y=>y.data));
const v=R.Resource.VersionInfo.createEmpty();v.setFileVersion(1,0,0,0,1033);v.setProductVersion(1,0,0,0,1033);
v.setStringValues({lang:1033,codepage:1200},{ProductName:'Kassett',FileDescription:'Kassett music player',OriginalFilename:'Kassett.exe'});v.outputToResourceEntries(r.entries);
const m=`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0"><trustInfo xmlns="urn:schemas-microsoft-com:asm.v3"><security><requestedPrivileges><requestedExecutionLevel level="asInvoker" uiAccess="false"/></requestedPrivileges></security></trustInfo><compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1"><application><supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/></application></compatibility><application xmlns="urn:schemas-microsoft-com:asm.v3"><windowsSettings><dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2, PerMonitor</dpiAwareness><dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware></windowsSettings></application></assembly>`;
r.entries.push({type:24,id:1,lang:1033,codepage:1200,bin:new TextEncoder().encode(m).buffer});
r.outputResource(x);fs.writeFileSync(A+'Kassett.exe',Buffer.from(x.generate()));
