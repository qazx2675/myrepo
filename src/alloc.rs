//! Freed blocks are kept per thread and handed out again, so the threads of a
//! search over many files do not wait on the allocator's one lock. Costs
//! nothing at start, which matters for scripts that call grep in a loop.

use std::alloc::{GlobalAlloc, Layout, System};
use std::cell::UnsafeCell;
use std::ptr::null_mut;

/// Block sizes are powers of two, 16 bytes to 128 KiB.
const CLASSES: usize = 14;
const LARGEST: usize = 16 << (CLASSES - 1);
/// Bytes of each size one thread may hold on to.
const KEEP: usize = 512 << 10;

struct Lists {
    /// each free block starts with the address of the next one
    head: [*mut u8; CLASSES],
    held: [u32; CLASSES],
}

thread_local! {
    static LISTS: UnsafeCell<Lists> = const { UnsafeCell::new(Lists { head: [null_mut(); CLASSES], held: [0; CLASSES] }) };
}

pub struct Cached;

/// The class and block layout a request is served from, if it is cached.
fn class(layout: Layout) -> Option<(usize, Layout)> {
    if layout.size() > LARGEST || layout.align() > 16 {
        return None;
    }
    let size = layout.size().max(16).next_power_of_two();
    let class = (size.trailing_zeros() - 4) as usize;
    // SAFETY: 16 is a power of two and `size` is small
    Some((class, unsafe { Layout::from_size_align_unchecked(size, 16) }))
}

// SAFETY: every block of a class comes from `System` with that class's layout,
// so any thread may reuse or release it.
unsafe impl GlobalAlloc for Cached {
    unsafe fn alloc(&self, layout: Layout) -> *mut u8 {
        let Some((class, block)) = class(layout) else { return System.alloc(layout) };
        LISTS.with(|lists| {
            let lists = &mut *lists.get();
            let head = lists.head[class];
            if head.is_null() {
                return System.alloc(block);
            }
            lists.head[class] = *head.cast::<*mut u8>();
            lists.held[class] -= 1;
            head
        })
    }

    unsafe fn dealloc(&self, ptr: *mut u8, layout: Layout) {
        let Some((class, block)) = class(layout) else { return System.dealloc(ptr, layout) };
        LISTS.with(|lists| {
            let lists = &mut *lists.get();
            if lists.held[class] as usize * block.size() >= KEEP {
                return System.dealloc(ptr, block);
            }
            *ptr.cast::<*mut u8>() = lists.head[class];
            lists.head[class] = ptr;
            lists.held[class] += 1;
        })
    }

    unsafe fn realloc(&self, ptr: *mut u8, layout: Layout, new_size: usize) -> *mut u8 {
        let old = class(layout);
        // SAFETY: the caller guarantees the new size is valid for this alignment
        let wanted = Layout::from_size_align_unchecked(new_size, layout.align());
        let new = class(wanted);
        match (old, new) {
            (Some((a, _)), Some((b, _))) if a == b => ptr,
            (None, None) => System.realloc(ptr, layout, new_size),
            _ => {
                let moved = self.alloc(wanted);
                if !moved.is_null() {
                    std::ptr::copy_nonoverlapping(ptr, moved, layout.size().min(new_size));
                    self.dealloc(ptr, layout);
                }
                moved
            }
        }
    }
}
