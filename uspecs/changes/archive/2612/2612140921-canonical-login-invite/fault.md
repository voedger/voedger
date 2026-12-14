# Membership query after invitation acceptance

`handleApplyJoinWorkspace` creates the Subject and sets the invitation to `Joined` in the same `c.sys.CUD` command. The command processor applies those records before running the synchronous collection projector. During that interval, `WaitForInviteState` can read `Joined` from the invitation document while `q.sys.Collection` still has no row for the new Subject. The test issues the collection query once and treats that empty result as final.

The canonical-login scenario passed 100 consecutive runs with normal scheduling. To isolate the timing, a temporary Go overlay delayed `ProjectorCollection` by 250 ms when processing a newly created `sys.Subject`. The unmodified scenario then failed at the same membership assertion as CI, with zero rows instead of one.
