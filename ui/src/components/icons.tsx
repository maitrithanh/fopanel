// Shared line icons use Iconsax (linear style).
// After `npx shadcn add`, change the generated 'lucide-react' import to '@/components/icons'.
import type { ComponentProps } from 'react'
import {
  Activity as ActivityI, Add, Archive as ArchiveI, ArrowDown2, ArrowRight2, ArrowUp2, Box1, Clock, CloseCircle, Code as CodeI,
  Copy as CopyI, Cpu as CpuI, Danger, Data, DocumentText, DocumentText1, DocumentUpload, Driver2, Edit2, ExportCurve, ExportSquare, Eye as EyeI, EyeSlash, Folder as FolderI, FolderAdd,
  Global, Import, InfoCircle, Key as KeyI, Link21, Logout, Monitor, Moon as MoonI, More, NoteAdd, People, Play as PlayI, Profile, Ram2, Refresh2, Save2,
  SearchNormal1, Setting2, SidebarLeft, Stop, Sun1, TickCircle, Timer1, Translate, Trash, type Icon,
} from 'iconsax-reactjs'
import { cn } from '@/lib/utils'

type Props = ComponentProps<'svg'>
const icon = (I: Icon) => (props: Props) => <I aria-hidden {...props} />

export const Activity = icon(ActivityI)
export const AppWindow = icon(Monitor)
export const Archive = icon(ArchiveI)
export const Boxes = icon(Box1)
export const ChevronDownIcon = icon(ArrowDown2)
export const ChevronRightIcon = icon(ArrowRight2)
export const ChevronUpIcon = icon(ArrowUp2)
export const CircleCheckIcon = icon(TickCircle)
export const Code = icon(CodeI)
export const Copy = icon(CopyI)
export const Cpu = icon(CpuI)
export const Disk = icon(Driver2)
export const Memory = icon(Ram2)
export const ExternalLink = icon(ExportSquare)
export const Eye = icon(EyeI)
export const EyeOff = icon(EyeSlash)
export const Database = icon(Data)
export const Download = icon(Import)
export const File = icon(DocumentText1)
export const FilePlus = icon(NoteAdd)
export const FileText = icon(DocumentText)
export const Folder = icon(FolderI)
export const FolderPlus = icon(FolderAdd)
export const Globe = icon(Global)
export const History = icon(Clock)
export const InfoIcon = icon(InfoCircle)
export const Languages = icon(Translate)
export const Key = icon(KeyI)
export const Link2 = icon(Link21)
export const LogOut = icon(Logout)
export const Moon = icon(MoonI)
export const MoreHorizontal = icon(More)
export const MoreHorizontalIcon = MoreHorizontal
export const OctagonXIcon = icon(CloseCircle)
export const PanelLeftIcon = icon(SidebarLeft)
export const Pencil = icon(Edit2)
export const Users = icon(People)
export const User = icon(Profile)
export const Play = icon(PlayI)
export const Plus = icon(Add)
export const RotateCw = icon(Refresh2)
export const Save = icon(Save2)
export const Search = icon(SearchNormal1)
export const Settings = icon(Setting2)
export const Square = icon(Stop)
export const Sun = icon(Sun1)
export const Timer = icon(Timer1)
export const Trash2 = icon(Trash)
export const TriangleAlert = icon(Danger)
export const TriangleAlertIcon = TriangleAlert
export const Upload = icon(ExportCurve)
export const UploadCloud = icon(DocumentUpload)

export const X = ({ className, ...props }: Props) => <Add aria-hidden className={cn('rotate-45', className)} {...props} />
export const XIcon = X

// Iconsax has no bare tick or spinner: the tick is the one inside TickCircle, the spinner is an arc in the same stroke.
const line = (d: string) => (props: Props) => (
  <svg aria-hidden width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" {...props}><path d={d} /></svg>
)
export const Check = line('m5.75 12.5 4.1 4.1 8.4-8.7')
export const CheckIcon = Check
export const Loader2Icon = line('M21 12a9 9 0 1 1-6.2-8.56')
