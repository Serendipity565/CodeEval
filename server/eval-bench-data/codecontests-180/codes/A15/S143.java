import java.util.Arrays;

import java.util.Scanner;

public class Main {
    public static void main(String[] args) {
        Scanner sc = new Scanner(System.in);
        int n = sc.nextInt();
        while (n-- > 0){
           String s = sc.next();
           if (s.length() == 1){
               System.out.println("0");
               continue;
           }
           int a[] = new int[50];
           for(int i = 0; i < s.length(); i++){
               a[s.charAt(i) - 'a']++;
//               System.out.println(a[s.charAt(i) - 'a']);
           }
            Arrays.sort(a);
           int sum = 0;
           int ans = 0;
           for(int i = 49; i >= 0; i--){
               if(a[i] >= 2){
                  sum++;
               }else if(a[i] == 1){
                   ans++;
                   if (ans == 2){
                       ans = 0;
                       sum++;
                   }
               }else{
                   break;
               }
           }
            System.out.println(sum);
        }
    }
}
