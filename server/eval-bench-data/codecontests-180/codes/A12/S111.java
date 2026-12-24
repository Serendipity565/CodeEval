import java.util.*;

public class Main {
    static int[] maxAndIndex(int[] a) {
        int max = Integer.MIN_VALUE, index = 0;
        for (int i = 0; i < a.length; i++) {
            if (a[i] >= max) {
                max = a[i];
                index = i;
            }
        }
        
        return new int[] {max, index};
    }
    
    public static void main(String[] args) {
        Scanner sc = new Scanner(System.in);
        int t = sc.nextInt();
        while (t-- > 0) {
            int n = sc.nextInt();
            int[] a = new int[n];
            for (int i = 0; i < n; i++) a[i] = sc.nextInt();
            
            if (a.length == 1) System.out.println(0);
            else {
                int last = a[a.length - 1], count = 0;
                int temp = maxAndIndex(a)[1];
                for (int i = a.length - 2; i >= temp; i--) {
                    if (a[i] > last) {
                        count++;
                        last = a[i];
                    }
                }
                System.out.println(count);
            }
        }
    }
}